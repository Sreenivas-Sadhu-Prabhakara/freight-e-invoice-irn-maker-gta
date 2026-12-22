package einv

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// published is a data file written by the version published before the law
// update: forward charge with credit, saved figure 12%.
func published(t *testing.T) *Register {
	t.Helper()
	raw, err := os.ReadFile("testdata/published.json")
	if err != nil {
		t.Fatal(err)
	}
	r := New()
	if err := json.Unmarshal(raw, r); err != nil {
		t.Fatal(err)
	}
	r.Normalise()
	return r
}

func on(date string, inv Invoice) Invoice { inv.Date = date; return inv }

func law(c Computed) string {
	for _, i := range c.Issues {
		if i.Field == "law" {
			return i.Level + ": " + i.Msg
		}
	}
	return ""
}

func TestHighRateByDate(t *testing.T) {
	for date, want := range map[string]Rate{"2025-09-21": 12000, "2025-09-22": 18000, "2026-12-05": 18000} {
		c := Compute(on(date, invoice(buyer(kaBuyer), freight(45000_00))), gta(GTAFCMHigh), DefaultParams(), asOf())
		if c.Lines[0].Rate != want || law(c) != "" {
			t.Errorf("%s: rate %s, want %s; %s", date, c.Lines[0].Rate, want, law(c))
		}
	}
	// The docs example: CGST 9% + SGST 9% of ₹45,000.
	c := Compute(invoice(buyer(kaBuyer), freight(45000_00)), gta(GTAFCMHigh), DefaultParams(), asOf())
	if c.CGST != 4050_00 || c.SGST != 4050_00 {
		t.Fatalf("docs example: %d %d", c.CGST, c.SGST)
	}
	// The two 5% cases did not change.
	for _, date := range []string{"2025-09-21", "2025-09-22"} {
		for opt, treatment := range map[GTAOption]string{GTANotOpted: "rcm", GTAFCMLow: "forward"} {
			l := Compute(on(date, invoice(buyer(kaBuyer), freight(100_00))), gta(opt), DefaultParams(), asOf()).Lines[0]
			if l.Rate != 5000 || l.Treatment != treatment {
				t.Errorf("%s %s: %+v", date, opt, l)
			}
		}
	}
}

func TestSmallConsignmentExemptionEnded(t *testing.T) {
	small := Line{Kind: LineExempt, Description: "Parcel", SAC: "996511", Amount: 700_00, Exempt: "consignee-limit"}
	r := New()
	if err := r.SetSupplier(gta(GTANotOpted)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Put(on("2022-07-17", invoice(buyer(kaBuyer), small))); err != nil {
		t.Fatalf("last day of the exemption: %v", err)
	}
	next := on("2022-07-18", invoice(buyer(kaBuyer), small))
	next.No = "SR/43"
	if _, err := r.Put(next); err == nil || !strings.Contains(err.Error(), "17 July 2022") {
		t.Fatalf("first day without it: %v", err)
	}
	// Exemptions by the goods carried stay.
	small.Exempt = "agri"
	if _, err := r.Put(on("2026-12-01", invoice(buyer(kaBuyer), small))); err != nil {
		t.Fatal(err)
	}
}

func TestGoodsSoldThroughOperator(t *testing.T) {
	b := buyer("")
	b.Kind = RecUnregistered
	get := func(date, eco string, opt GTAOption) Computed {
		inv := on(date, invoice(b, freight(1000_00)))
		inv.EcoGoods = eco
		return Compute(inv, gta(opt), DefaultParams(), asOf())
	}
	if c := get("2026-10-31", "yes", GTANotOpted); c.Lines[0].Treatment != "exempt" || law(c) != "" {
		t.Fatalf("last exempt day: %+v %s", c.Lines[0], law(c))
	}
	if c := get("2026-11-01", "no", GTANotOpted); c.Lines[0].Treatment != "exempt" || law(c) != "" {
		t.Fatalf("other goods stay exempt: %+v %s", c.Lines[0], law(c))
	}
	if c := get("2026-11-01", "", GTANotOpted); !strings.HasPrefix(law(c), "error") {
		t.Fatalf("must ask: %+v", c.Issues)
	}
	// Never reverse charge: this customer is not on the list.
	for opt, want := range map[GTAOption]Paise{GTANotOpted: 50_00, GTAFCMLow: 50_00, GTAFCMHigh: 180_00} {
		c := get("2026-11-01", "yes", opt)
		if c.Lines[0].Treatment != "forward" || c.CGST+c.SGST != want || c.Payable != 1000_00+want || c.Title != "Tax invoice" {
			t.Errorf("%s: %+v", opt, c)
		}
	}
}

func TestSchemaVersionByDocumentDate(t *testing.T) {
	s, p := gta(GTANotOpted), DefaultParams()
	version := func(date string) string {
		inv := on(date, invoice(buyer(tnBuyer), freight(100_00)))
		pl, err := BuildPayload(inv, s, p, Compute(inv, s, p, mustDay("2027-02-01")))
		if err != nil {
			t.Fatal(err)
		}
		return pl.Version
	}
	if a, b := version("2026-12-31"), version("2027-01-01"); a != "1.1" || b != "1.2" {
		t.Fatalf("%s then %s", a, b)
	}
	p.IRPSchema12From = "2027-01-15"
	if v := version("2027-01-14"); v != "1.1" {
		t.Fatalf("the date is a setting: %s", v)
	}
	p.IRPSchema12From = ""
	if p.Validate() == nil {
		t.Fatal("a missing date must be refused")
	}
}

func TestPublishedFileKeepsItsValues(t *testing.T) {
	r := published(t)
	want := map[string]Paise{ // totals the published version showed
		"2025-26/INV/OLD/1": 50400_00, "2026-27/INV/NEW/1": 50400_00, "2026-27/INV/NEW/2": 50400_00,
		"2026-27/INV/SMALL/1": 1400_00, "2026-27/INV/ECO/1": 900_00, "2026-27/CRN/CN/1": 50400_00,
	}
	check := func(when string) {
		t.Helper()
		if len(r.Invoices) != len(want) {
			t.Fatalf("%s: %d invoices", when, len(r.Invoices))
		}
		for _, s := range r.List(asOf()) {
			if s.Total != want[s.ID] {
				t.Errorf("%s: %s total %d, want %d", when, s.ID, s.Total, want[s.ID])
			}
			// Flagged: everything but the invoice under the old rule and the credit note.
			if s.Law != (s.No != "OLD/1" && s.No != "CN/1") {
				t.Errorf("%s: %s flagged %v", when, s.ID, s.Law)
			}
		}
	}
	check("opened")

	// The saved 12% is reported, not changed, and blocks new invoices until replaced.
	if o := r.Params.Outdated(); len(o) != 1 || o[0].Current != 18000 || r.Params.GTAForwardHighRate != 12000 {
		t.Fatalf("outdated: %+v", o)
	}
	if _, err := r.Put(invoice(buyer(kaBuyer), freight(1))); err == nil || !strings.Contains(err.Error(), "18%") {
		t.Fatalf("new invoice at 12%%: %v", err)
	}
	if _, err := r.Payload("2026-27/INV/NEW/2", asOf()); err == nil {
		t.Fatal("no IRP file at the ended rate")
	}

	r.Params.GTAForwardHighRate = 18000
	if len(r.Params.Outdated()) != 0 {
		t.Fatal("still outdated")
	}
	check("after the new rate")
	if err := r.SetSupplier(gta(GTANotOpted)); err != nil {
		t.Fatal(err)
	}
	check("after a change of option")
	if err := r.SetSupplier(gta(GTAFCMHigh)); err != nil {
		t.Fatal(err)
	}

	// Saving a draft again is what moves it to the new rate.
	inv, _ := r.Get("2026-27/INV/NEW/2")
	inv, err := r.Put(inv)
	if c := r.Compute(inv, asOf()); err != nil || c.Total != 53100_00 || law(c) != "" {
		t.Fatalf("saved again: %v %d %s", err, c.Total, law(c))
	}
}

// An owner who had already typed 18% got it on every date in the published
// version, so its older invoices carry a rate that had not begun.
func TestRateFromBeforeItBeganIsFlagged(t *testing.T) {
	r := New()
	if err := r.SetSupplier(gta(GTAFCMHigh)); err != nil {
		t.Fatal(err)
	}
	for no, date := range map[string]string{"A/1": "2025-09-21", "A/2": "2025-09-22"} {
		inv := on(date, invoice(buyer(kaBuyer), freight(45000_00)))
		inv.No = no
		r.Invoices = append(r.Invoices, inv)
	}
	r.Normalise()
	for _, s := range r.List(asOf()) {
		if s.Total != 53100_00 || s.Law != (s.No == "A/1") {
			t.Errorf("%s: total %d, flagged %v", s.No, s.Total, s.Law)
		}
	}
	old, _ := r.Get("2025-26/INV/A/1")
	for _, i := range r.Compute(old, asOf()).Issues {
		if i.Field == "gtaTax" {
			t.Errorf("the settings did not change: %s", i.Msg)
		}
	}
	old, err := r.Put(old)
	if c := r.Compute(old, asOf()); err != nil || c.Total != 50400_00 || law(c) != "" {
		t.Fatalf("saved again: %v %d %s", err, c.Total, law(c))
	}
}

func TestNoteMessages(t *testing.T) {
	r := published(t)
	r.Params.GTAForwardHighRate = 18000
	note := func(ref, date string) Computed {
		inv := on("2026-12-06", invoice(buyer(kaBuyer), freight(45000_00)))
		inv.DocType, inv.No, inv.RefNo, inv.RefDate = "CRN", "CN/9", ref, date
		return r.Compute(inv, asOf())
	}
	missing := func(c Computed) bool {
		for _, i := range c.Issues {
			if strings.Contains(i.Msg, "is in this register") {
				return true
			}
		}
		return false
	}
	// A credit note that rightly reverses 12% is not told to credit itself.
	c := note("NEW/1", "2026-11-20")
	if m := law(c); c.Total != 50400_00 || !strings.HasPrefix(m, "warn") || strings.Contains(m, "raise a credit note") || missing(c) {
		t.Fatalf("%d %s", c.Total, m)
	}
	// An invoice with an IRN is locked, so it is not told to save itself again.
	locked, _ := r.Get("2026-27/INV/NEW/1")
	for _, attached := range []bool{false, true} {
		if locked.IRN = nil; attached {
			locked.IRN = &IRNRecord{}
		}
		if m := law(r.Compute(locked, asOf())); strings.Contains(m, "save this invoice again") == attached || !strings.Contains(m, "credit note") {
			t.Errorf("IRN %v: %s", attached, m)
		}
	}
	// The date typed one day out finds no invoice, and the rate changes with it.
	if c = note("NEW/1", "2026-11-21"); c.Total != 53100_00 || !missing(c) {
		t.Fatalf("a wrong date must be said: %d %+v", c.Total, c.Issues)
	}
}

// Notification 06/2026 gives delivery services for these goods one rate, 5%.
func TestHighRateOnOperatorGoodsNamesTheOtherRate(t *testing.T) {
	b := buyer("")
	b.Kind = RecUnregistered
	inv := on("2026-11-01", invoice(b, freight(1000_00)))
	inv.EcoGoods = "yes"
	for opt, want := range map[GTAOption]bool{GTAFCMHigh: true, GTAFCMLow: false, GTANotOpted: false} {
		basis := Compute(inv, gta(opt), DefaultParams(), asOf()).Lines[0].Basis
		if strings.Contains(basis, "06/2026") != want {
			t.Errorf("%s: %s", opt, basis)
		}
	}
}

func TestNotesFollowTheOriginal(t *testing.T) {
	r := published(t)
	r.Params.GTAForwardHighRate = 18000
	note := func(typ, no, ref, date string) Invoice {
		inv := on("2026-12-06", invoice(buyer(kaBuyer), freight(45000_00)))
		inv.DocType, inv.No, inv.RefNo, inv.RefDate = typ, no, ref, date
		out, err := r.Put(inv)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, tc := range []struct {
		typ, ref, date string
		want           Rate
	}{
		{"CRN", "OLD/1", "2025-08-10", 12000},
		{"DBN", "OLD/1", "2025-08-10", 12000},
		{"CRN", "NEW/1", "2026-11-20", 12000}, // reverses what was charged, even wrongly
		{"DBN", "NEW/1", "2026-11-20", 18000}, // adds tax, so at the right rate
		{"CRN", "ELSEWHERE", "2025-09-21", 12000},
		{"CRN", "ELSEWHERE", "2025-09-22", 18000},
	} {
		inv := note(tc.typ, tc.typ+"/"+tc.ref[:3]+tc.date[8:], tc.ref, tc.date)
		if got := r.Compute(inv, asOf()).Lines[0].Rate; got != tc.want {
			t.Errorf("%s against %s of %s: %s, want %s", tc.typ, tc.ref, tc.date, got, tc.want)
		}
	}
}
