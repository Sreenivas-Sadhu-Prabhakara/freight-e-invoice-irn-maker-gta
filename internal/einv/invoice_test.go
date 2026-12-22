package einv

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Fixture GSTINs carry valid check characters (computed with GSTINChecksumOK).
const (
	ownGSTIN   = "29ABCDE1234F1ZW" // Karnataka
	kaBuyer    = "29AAACG4321M1ZJ" // Karnataka
	tnBuyer    = "33AABCT1234K1ZM" // Tamil Nadu
	asOfString = "2026-12-08"
)

func asOf() time.Time { return mustDay(asOfString).Add(12 * time.Hour) }

func gta(opt GTAOption) Supplier {
	return Supplier{GSTIN: ownGSTIN, LegalName: "Sharada Roadlines", Addr1: "12 Yeshwanthpur Industrial Area", Location: "Bengaluru",
		PIN: "560022", Category: CatGTA, GTAOption: opt, AATO: 8_00_00_000_00}
}

func forwarder(aato Paise) Supplier {
	s := gta(GTANotOpted)
	s.Category, s.AATO = CatForwarder, aato
	return s
}

func buyer(gstin string) Buyer {
	return Buyer{GSTIN: gstin, LegalName: "Kaveri Textiles Pvt Ltd", Addr1: "Plot 4, SIPCOT", Location: "Hosur", PIN: "635126"}
}

func freight(amount Paise) Line {
	return Line{Kind: LineGTA, Description: "Freight, full truck load", SAC: "996511", CNote: "CN-1042",
		Vehicle: "ka 01 ab 1234", From: "Bengaluru", To: "Hosur", Amount: amount}
}

func invoice(b Buyer, lines ...Line) Invoice {
	return Invoice{DocType: "INV", No: "SR/2026-27/0042", Date: "2026-12-05", Buyer: b, Lines: lines}
}

func errorsOf(c Computed) []string {
	var out []string
	for _, i := range c.Issues {
		if i.Level == "error" {
			out = append(out, i.Msg)
		}
	}
	return out
}

func TestGTAReverseChargeInterState(t *testing.T) {
	c := Compute(invoice(buyer(tnBuyer), freight(45000_00)), gta(GTANotOpted), DefaultParams(), asOf())
	if errs := errorsOf(c); len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	lt := c.Lines[0]
	if lt.Treatment != "rcm" || lt.Rate != 5000 || lt.IGST != 2250_00 || lt.CGST != 0 {
		t.Fatalf("line: %+v", lt)
	}
	if c.Intra || c.POS != 33 || !c.ReverseCharge || c.RCMTax != 2250_00 {
		t.Fatalf("computed: intra %v pos %d rcm %v %d", c.Intra, c.POS, c.ReverseCharge, c.RCMTax)
	}
	// The recipient pays the tax to the government, not to the GTA.
	if c.Payable != 45000_00 || c.Total != 47250_00 {
		t.Fatalf("payable %d total %d", c.Payable, c.Total)
	}
	if c.Applicability.Status != "voluntary" || !strings.Contains(c.Applicability.Reasons[0], "13/2020") {
		t.Fatalf("a GTA is exempt from e-invoicing: %+v", c.Applicability)
	}
	if c.Title != "Tax invoice" || c.Status != "ready" {
		t.Fatalf("title %q status %q", c.Title, c.Status)
	}
	if c.Words != "Rupees Forty Five Thousand Only" {
		t.Fatalf("words %q", c.Words)
	}
}

func TestGTAForwardChargeIntraState(t *testing.T) {
	c := Compute(invoice(buyer(kaBuyer), freight(10010_01)), gta(GTAFCMHigh), DefaultParams(), asOf())
	lt := c.Lines[0]
	// 9% of ₹10,010.01 = ₹900.9009, rounded half up to ₹900.90 on each half.
	if lt.Treatment != "forward" || lt.Rate != 18000 || lt.CGST != 900_90 || lt.SGST != 900_90 || lt.IGST != 0 {
		t.Fatalf("line: %+v", lt)
	}
	if !c.Intra || c.ReverseCharge || c.Payable != c.Total || c.Total != 10010_01+1801_80 {
		t.Fatalf("computed: %+v", c)
	}
	c5 := Compute(invoice(buyer(kaBuyer), freight(1000_00)), gta(GTAFCMLow), DefaultParams(), asOf())
	if c5.Lines[0].Rate != 5000 || c5.CGST != 25_00 || c5.SGST != 25_00 {
		t.Fatalf("5%% forward: %+v", c5.Lines[0])
	}
}

func TestHalfRateRoundsEachShare(t *testing.T) {
	// 2.5% of ₹1,001.01 = ₹25.02525 → ₹25.03 on each of CGST and SGST.
	c := Compute(invoice(buyer(kaBuyer), freight(1001_01)), gta(GTAFCMLow), DefaultParams(), asOf())
	if c.CGST != 25_03 || c.SGST != 25_03 {
		t.Fatalf("cgst %d sgst %d", c.CGST, c.SGST)
	}
}

func TestUnregisteredRecipients(t *testing.T) {
	b := buyer("")
	b.Kind = RecUnregistered
	inv := invoice(b, freight(9000_00))
	inv.Handover = 33
	c := Compute(inv, gta(GTANotOpted), DefaultParams(), asOf())
	if c.Lines[0].Treatment != "exempt" || c.Total != 9000_00 || c.Title != "Bill of supply" {
		t.Fatalf("individual: %+v title %q", c.Lines[0], c.Title)
	}
	if c.Applicability.Status != "not-applicable" || c.Status != "no-irn" {
		t.Fatalf("applicability %+v status %s", c.Applicability, c.Status)
	}
	if c.POS != 33 || c.Intra || !strings.Contains(c.POSBasis, "12(8)(b)") {
		t.Fatalf("place of supply %d %q", c.POS, c.POSBasis)
	}

	// An unregistered body corporate is on the reverse-charge list.
	b.Kind = RecBodyCorporate
	inv = invoice(b, freight(9000_00))
	c = Compute(inv, gta(GTANotOpted), DefaultParams(), asOf())
	if c.Lines[0].Treatment != "rcm" || !c.Intra || c.CGST != 225_00 {
		t.Fatalf("body corporate: %+v", c.Lines[0])
	}
	if c.Applicability.Status != "not-applicable" {
		t.Fatal("no GSTIN, no B2B e-invoice")
	}
}

func TestApplicabilityThreshold(t *testing.T) {
	line := Line{Kind: LineTaxable, Description: "Ocean freight forwarding", SAC: "996799", Amount: 20000_00, Rate: 18000}
	p := DefaultParams()
	over := Compute(invoice(buyer(tnBuyer), line), forwarder(p.EInvoiceThreshold+1), p, asOf())
	if over.Applicability.Status != "mandatory" || over.IGST != 3600_00 {
		t.Fatalf("over: %+v igst %d", over.Applicability, over.IGST)
	}
	at := Compute(invoice(buyer(tnBuyer), line), forwarder(p.EInvoiceThreshold), p, asOf())
	if at.Applicability.Status != "voluntary" {
		t.Fatalf("at the threshold is not over it: %+v", at.Applicability)
	}
	if !strings.Contains(over.Applicability.Reasons[0], "Check current rules") {
		t.Fatal("threshold must be labelled")
	}
}

func TestReportingWindowWarning(t *testing.T) {
	line := Line{Kind: LineTaxable, Description: "Warehousing", SAC: "996729", Amount: 5000_00, Rate: 18000}
	inv := invoice(buyer(tnBuyer), line)
	inv.Date = "2026-10-01"
	c := Compute(inv, forwarder(20_00_00_000_00), DefaultParams(), asOf())
	found := false
	for _, is := range c.Issues {
		found = found || (is.Field == "date" && is.Level == "warn" && strings.Contains(is.Msg, "within 30 days"))
	}
	if !found {
		t.Fatalf("expected the reporting-window warning: %+v", c.Issues)
	}
	small := Compute(inv, forwarder(6_00_00_000_00), DefaultParams(), asOf())
	for _, is := range small.Issues {
		if is.Field == "date" {
			t.Fatalf("below the window's turnover there is no warning: %+v", is)
		}
	}
}

func TestExemptLinesAndLimits(t *testing.T) {
	p := DefaultParams()
	ok := Line{Kind: LineExempt, Description: "Paddy", SAC: "996511", Amount: 20000_00, Exempt: "agri"}
	small := Line{Kind: LineExempt, Description: "Parcel", SAC: "996511", Amount: 1500_00, Exempt: "carriage-limit"}
	over := Line{Kind: LineExempt, Description: "Parcel", SAC: "996511", Amount: 1500_01, Exempt: "carriage-limit"}
	cons := Line{Kind: LineExempt, Description: "Parcel", SAC: "996511", Amount: 751_00, Exempt: "consignee-limit"}
	// The small-consignment exemptions last applied on 17 July 2022.
	then := func(l ...Line) Invoice {
		i := invoice(buyer(kaBuyer), l...)
		i.Date = "2022-07-17"
		return i
	}
	c := Compute(then(ok, small), gta(GTANotOpted), p, asOf())
	if len(errorsOf(c)) != 0 || c.Total != 21500_00 || c.Title != "Bill of supply" || c.Applicability.Status != "not-applicable" {
		t.Fatalf("exempt invoice: %v %+v", errorsOf(c), c.Applicability)
	}
	if errs := errorsOf(Compute(then(over), gta(GTANotOpted), p, asOf())); len(errs) != 1 || !strings.Contains(errs[0], "single-carriage") {
		t.Fatalf("over the carriage limit: %v", errs)
	}
	if errs := errorsOf(Compute(then(cons), gta(GTANotOpted), p, asOf())); len(errs) != 1 || !strings.Contains(errs[0], "single-consignee") {
		t.Fatalf("over the consignee limit: %v", errs)
	}
	// One exempt line and one taxable: a tax invoice, rate 0 on the exempt line.
	mixed := Compute(invoice(buyer(kaBuyer), ok, freight(1000_00)), gta(GTANotOpted), p, asOf())
	if mixed.Title != "Tax invoice" || mixed.Lines[0].Rate != 0 || mixed.Lines[1].Treatment != "rcm" {
		t.Fatalf("mixed: %+v", mixed.Lines)
	}
}

func TestValidation(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Invoice, *Supplier)
		want string
	}{
		{"leading zero", func(i *Invoice, _ *Supplier) { i.No = "0042" }, "Document number"},
		{"too long", func(i *Invoice, _ *Supplier) { i.No = "SR/2026-27/000042" }, "Document number"},
		{"future", func(i *Invoice, _ *Supplier) { i.Date = "2026-12-09" }, "future"},
		{"bad buyer", func(i *Invoice, _ *Supplier) { i.Buyer.GSTIN = "33AABCT1234K1ZN" }, "check character"},
		{"own gstin", func(i *Invoice, _ *Supplier) { i.Buyer.GSTIN = ownGSTIN }, "your own"},
		{"no pin", func(i *Invoice, _ *Supplier) { i.Buyer.PIN = "" }, "PIN"},
		{"supplier", func(_ *Invoice, s *Supplier) { s.GSTIN = "" }, "Your GSTIN"},
		{"sac", func(i *Invoice, _ *Supplier) { i.Lines[0].SAC = "8704" }, "services code"},
		{"amount", func(i *Invoice, _ *Supplier) { i.Lines[0].Amount = 0 }, "no amount"},
		{"no rate", func(i *Invoice, _ *Supplier) { i.Lines[0].Kind = LineTaxable }, "no rate"},
		{"no lines", func(i *Invoice, _ *Supplier) { i.Lines = nil }, "no lines"},
		{"doc type", func(i *Invoice, _ *Supplier) { i.DocType = "BOS" }, "INV, CRN or DBN"},
	}
	for _, tc := range cases {
		inv, s := invoice(buyer(tnBuyer), freight(1000_00)), gta(GTANotOpted)
		tc.edit(&inv, &s)
		errs := errorsOf(Compute(inv, s, DefaultParams(), asOf()))
		if len(errs) == 0 || !strings.Contains(strings.Join(errs, "|"), tc.want) {
			t.Errorf("%s: want an error containing %q, got %v", tc.name, tc.want, errs)
		}
	}
	// A 16-character number is the maximum and is fine.
	inv := invoice(buyer(tnBuyer), freight(1000_00))
	inv.No = "SR/2026-27/00042"
	if errs := errorsOf(Compute(inv, gta(GTANotOpted), DefaultParams(), asOf())); len(errs) != 0 {
		t.Fatalf("16 characters: %v", errs)
	}
}

func TestFinancialYearAndKey(t *testing.T) {
	if FinancialYear(mustDay("2026-03-31")) != "2025-26" || FinancialYear(mustDay("2026-04-01")) != "2026-27" || FinancialYear(mustDay("2099-12-31")) != "2099-00" {
		t.Fatal("financial year")
	}
	inv := Invoice{DocType: "inv", No: " sr/1 ", Date: "2026-04-01"}
	inv.Normalise()
	if inv.Key() != "2026-27/INV/SR/1" {
		t.Fatalf("key %q", inv.Key())
	}
}

func TestPayload(t *testing.T) {
	inv := invoice(buyer(tnBuyer), freight(45000_00), Line{Kind: LineTaxable, Description: "Loading charges", SAC: "996719", Amount: 1200_50, Rate: 18000})
	s, p := gta(GTANotOpted), DefaultParams()
	c := Compute(inv, s, p, asOf())
	pl, err := BuildPayload(inv, s, p, c)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(pl)
	js := string(raw)
	for _, want := range []string{
		`"Version":"1.1"`, `"RegRev":"Y"`, `"SupTyp":"B2B"`, `"Typ":"INV"`, `"No":"SR/2026-27/0042"`, `"Dt":"05/12/2026"`,
		`"Gstin":"29ABCDE1234F1ZW"`, `"Pin":560022`, `"Stcd":"29"`, `"Pos":"33"`, `"Stcd":"33"`,
		`"HsnCd":"996511"`, `"IsServc":"Y"`, `"GstRt":5,`, `"IgstAmt":2250.00`, `"GstRt":18`, `"IgstAmt":216.09`,
		`"PrdDesc":"Freight, full truck load · CN CN-1042 · Veh KA01AB1234 · Bengaluru to Hosur"`,
		`"AssVal":46200.50`, `"IgstVal":2466.09`, `"TotInvVal":48666.59`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("payload lacks %s\n%s", want, js)
		}
	}
	if strings.Contains(js, "RefDtls") {
		t.Error("an invoice has no RefDtls")
	}

	cn := inv
	cn.DocType, cn.No, cn.RefNo, cn.RefDate = "CRN", "CN/0001", "SR/2026-27/0042", "2026-12-05"
	pl, err = BuildPayload(cn, s, p, Compute(cn, s, p, asOf()))
	if err != nil || pl.RefDtls == nil || pl.RefDtls.PrecDocDtls[0].InvDt != "05/12/2026" {
		t.Fatalf("credit note: %+v %v", pl.RefDtls, err)
	}

	bad := inv
	bad.No = "0X"
	if _, err := BuildPayload(bad, s, p, Compute(bad, s, p, asOf())); err == nil {
		t.Fatal("an invoice with errors must not produce a payload")
	}
	b2c := invoice(buyer(""), freight(100_00))
	b2c.Buyer.Kind = RecFactory
	if _, err := BuildPayload(b2c, s, p, Compute(b2c, s, p, asOf())); err == nil || !strings.Contains(err.Error(), "B2B") {
		t.Fatalf("no payload without a buyer GSTIN: %v", err)
	}
}

func TestMainSAC(t *testing.T) {
	inv := invoice(buyer(kaBuyer), freight(100), Line{SAC: "996719", Amount: 500}, Line{SAC: "996729", Amount: 500})
	if MainSAC(inv) != "996719" {
		t.Fatal(MainSAC(inv))
	}
}
