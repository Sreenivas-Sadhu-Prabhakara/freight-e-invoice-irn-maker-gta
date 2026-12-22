package einv

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// IST is the zone every GST date is in.
var IST = time.FixedZone("IST", 5*3600+1800)

// Category is what kind of logistics business the supplier is. It decides
// whether e-invoicing can be mandatory at all.
type Category string

const (
	CatGTA       Category = "gta"       // goods transport agency: road, issues consignment notes
	CatForwarder Category = "forwarder" // freight forwarder, NVOCC, customs broker
	Cat3PL       Category = "3pl"       // warehousing, handling, contract logistics
	CatOther     Category = "other"
)

// GTAOption is whether a GTA has declared that it pays GST itself.
type GTAOption string

const (
	GTANotOpted GTAOption = "rcm"   // no declaration: the recipient pays under reverse charge
	GTAFCMLow   GTAOption = "fcm5"  // forward charge at the low rate, without input tax credit
	GTAFCMHigh  GTAOption = "fcm12" // forward charge at the high rate, with input tax credit; the id predates the 18% rate and is kept for saved files
)

// Supplier is the business issuing the invoices.
type Supplier struct {
	GSTIN     string    `json:"gstin"`
	LegalName string    `json:"legalName"`
	TradeName string    `json:"tradeName"`
	Addr1     string    `json:"addr1"`
	Addr2     string    `json:"addr2"`
	Location  string    `json:"location"`
	PIN       string    `json:"pin"`
	Phone     string    `json:"phone"`
	Email     string    `json:"email"`
	Category  Category  `json:"category"`
	GTAOption GTAOption `json:"gtaOption"`
	// AATO is the highest aggregate turnover in any financial year from
	// 2017-18, which is what the e-invoice threshold is tested against.
	AATO Paise `json:"aato"`
	// Bank and terms lines printed at the foot of the invoice.
	PaymentNote string `json:"paymentNote"`
}

// RecipientKind is who the freight is billed to. The GTA reverse charge falls
// on a closed list of recipient kinds.
type RecipientKind string

const (
	RecRegistered    RecipientKind = "registered"
	RecFactory       RecipientKind = "factory"
	RecSociety       RecipientKind = "society"
	RecCoop          RecipientKind = "coop"
	RecBodyCorporate RecipientKind = "body-corporate"
	RecPartnership   RecipientKind = "partnership"
	RecCasual        RecipientKind = "casual"
	RecUnregistered  RecipientKind = "unregistered" // an individual or anyone not on the list
)

var recipientLabels = map[RecipientKind]string{
	RecRegistered:    "Person registered under GST",
	RecFactory:       "Factory registered under the Factories Act, 1948 or the OSH Code, 2020",
	RecSociety:       "Registered society",
	RecCoop:          "Co-operative society",
	RecBodyCorporate: "Body corporate",
	RecPartnership:   "Partnership firm or association of persons",
	RecCasual:        "Casual taxable person",
	RecUnregistered:  "Unregistered individual or other person",
}

// Buyer is the recipient of the freight service.
type Buyer struct {
	GSTIN     string        `json:"gstin"`
	LegalName string        `json:"legalName"`
	TradeName string        `json:"tradeName"`
	Addr1     string        `json:"addr1"`
	Addr2     string        `json:"addr2"`
	Location  string        `json:"location"`
	PIN       string        `json:"pin"`
	State     int           `json:"state"`
	Phone     string        `json:"phone"`
	Email     string        `json:"email"`
	Kind      RecipientKind `json:"kind"`
}

// LineKind is how one line of the invoice is taxed.
type LineKind string

const (
	LineGTA     LineKind = "gta"     // GTA freight by road: RCM or forward charge by the rules
	LineTaxable LineKind = "taxable" // any other service at the rate on the line, forward charge
	LineExempt  LineKind = "exempt"  // an exempt carriage, with the reason
)

// Exemption reasons for GTA freight. The two limits are tested against the
// line amount and ended on SmallLoadsEnded.
var ExemptReasons = map[string]string{
	"agri":            "Agricultural produce",
	"essentials":      "Milk, salt, food grain (including flour, pulses and rice)",
	"manure":          "Organic manure",
	"newspaper":       "Newspapers or magazines registered with the Registrar of Newspapers",
	"relief":          "Relief materials for victims of a natural or man-made disaster",
	"defence":         "Defence or military equipment",
	"carriage-limit":  "Freight on a single carriage within the small-consignment limit",
	"consignee-limit": "Freight for all goods to a single consignee within the small-consignment limit",
	"other":           "Other exemption (state it in the description)",
}

// Line is one charge on the invoice.
type Line struct {
	Kind        LineKind `json:"kind"`
	Description string   `json:"description"`
	SAC         string   `json:"sac"`
	CNote       string   `json:"cnote"`   // consignment note number
	Vehicle     string   `json:"vehicle"` // vehicle registration
	From        string   `json:"from"`
	To          string   `json:"to"`
	Amount      Paise    `json:"amount"`
	Rate        Rate     `json:"rate"`   // only for LineTaxable
	Exempt      string   `json:"exempt"` // only for LineExempt
}

// Invoice is one freight invoice, credit note or debit note.
type Invoice struct {
	ID       string `json:"id"`
	DocType  string `json:"docType"` // INV, CRN or DBN
	No       string `json:"no"`
	Date     string `json:"date"` // YYYY-MM-DD
	Buyer    Buyer  `json:"buyer"`
	Lines    []Line `json:"lines"`
	Notes    string `json:"notes"`
	RefNo    string `json:"refNo"`   // the original invoice, for a credit or debit note
	RefDate  string `json:"refDate"` // YYYY-MM-DD
	Handover int    `json:"handoverState"`
	// EcoGoods is "yes" or "no" for freight to an unregistered person: were the
	// goods sold through an e-commerce operator? "" is not answered.
	EcoGoods string `json:"ecoGoods,omitempty"`

	// GTATax is what the invoice was saved with, so that a later change of rate
	// or option cannot change an invoice already made.
	GTATax    *GTATax       `json:"gtaTax,omitempty"`
	IRN       *IRNRecord    `json:"irn,omitempty"`
	Cancelled *Cancellation `json:"cancelled,omitempty"`
}

// GTATax is the GTA option and rates one invoice is worked out with.
type GTATax struct {
	Option      GTAOption `json:"option"`
	RCMRate     Rate      `json:"rcmRate"`
	ForwardRate Rate      `json:"forwardRate"`
}

// gtaTaxOn picks the option and rates in force for a supply on a day.
func gtaTaxOn(s Supplier, p Params, day time.Time) GTATax {
	t := GTATax{s.GTAOption, p.GTARCMRate, p.GTAForwardLowRate}
	if s.GTAOption == GTAFCMHigh {
		t.ForwardRate = p.gtaHighRateOn(day)
	}
	return t
}

// wrongRate reports whether the tax uses the high rate from the other side of
// GTAHighRateFrom: 12% after it ended, or 18% before it began.
func (t GTATax) wrongRate(day time.Time) bool {
	if onOrAfter(day, GTAHighRateFrom) {
		return t.Option == GTAFCMHigh && t.ForwardRate == gtaHighRateBefore
	}
	return t.Option == GTAFCMHigh && t.ForwardRate == gtaHighRateNow
}

// IRNRecord is what the IRP returned for this invoice, checked and kept.
type IRNRecord struct {
	Irn           string   `json:"irn"`
	AckNo         string   `json:"ackNo"`
	AckDt         string   `json:"ackDt"`
	SignedQRCode  string   `json:"signedQrCode"`
	SignedInvoice string   `json:"signedInvoice,omitempty"`
	Signature     string   `json:"signature"` // what was established about the signature
	AttachedAt    string   `json:"attachedAt"`
	Notes         []string `json:"notes,omitempty"`
}

// Cancellation records that the IRN was cancelled on the IRP.
type Cancellation struct {
	Reason int    `json:"reason"`
	Remark string `json:"remark"`
	At     string `json:"at"`
}

// CancelReasons are the IRP's cancellation reason codes.
var CancelReasons = map[int]string{1: "Duplicate", 2: "Data entry mistake", 3: "Order cancelled", 4: "Others"}

// Issue is a problem found with an invoice. An "error" stops the IRP payload
// being produced; a "warn" does not.
type Issue struct {
	Level string `json:"level"`
	Field string `json:"field"`
	Msg   string `json:"msg"`
}

// LineTax is how one line came out.
type LineTax struct {
	Treatment string `json:"treatment"` // forward, rcm or exempt
	Rate      Rate   `json:"rate"`
	Basis     string `json:"basis"`
	Taxable   Paise  `json:"taxable"`
	CGST      Paise  `json:"cgst"`
	SGST      Paise  `json:"sgst"`
	IGST      Paise  `json:"igst"`
	Total     Paise  `json:"total"`
}

// Applicability is whether the invoice needs an IRN.
type Applicability struct {
	Status  string   `json:"status"` // mandatory, voluntary, not-applicable
	Reasons []string `json:"reasons"`
}

// Computed is everything worked out from an invoice.
type Computed struct {
	FY            string        `json:"fy"`
	Title         string        `json:"title"`
	SupplierState int           `json:"supplierState"`
	POS           int           `json:"pos"`
	POSBasis      string        `json:"posBasis"`
	Intra         bool          `json:"intra"`
	ReverseCharge bool          `json:"reverseCharge"`
	Lines         []LineTax     `json:"lines"`
	Taxable       Paise         `json:"taxable"`
	CGST          Paise         `json:"cgst"`
	SGST          Paise         `json:"sgst"`
	IGST          Paise         `json:"igst"`
	Total         Paise         `json:"total"`
	RCMTax        Paise         `json:"rcmTax"`
	Payable       Paise         `json:"payable"`
	Words         string        `json:"words"`
	Applicability Applicability `json:"applicability"`
	Schema        string        `json:"schema"` // the IRP file's schema version
	Issues        []Issue       `json:"issues"`
	Status        string        `json:"status"` // draft, ready, irn, cancelled, no-irn
}

// The IRP's document number rule: up to 16 characters of letters, digits, /
// and -, not starting with 0, / or -.
var docNoRE = regexp.MustCompile(`^[A-Z1-9][A-Z0-9/-]{0,15}$`)
var sacRE = regexp.MustCompile(`^99[0-9]{2}([0-9]{2}){0,2}$`)

// ParseDay reads YYYY-MM-DD in IST.
func ParseDay(raw string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(raw), IST)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date (YYYY-MM-DD)", raw)
	}
	return t, nil
}

// FinancialYear is the April–March year a date falls in, "2025-26".
func FinancialYear(d time.Time) string {
	y := d.Year()
	if d.Month() < time.April {
		y--
	}
	return fmt.Sprintf("%d-%02d", y, (y+1)%100)
}

// Normalise tidies an invoice as typed: upper-case identifiers, default kinds.
func (inv *Invoice) Normalise() {
	inv.DocType = strings.ToUpper(strings.TrimSpace(inv.DocType))
	if inv.DocType == "" {
		inv.DocType = "INV"
	}
	inv.No = strings.ToUpper(strings.TrimSpace(inv.No))
	inv.Date = strings.TrimSpace(inv.Date)
	inv.Buyer.GSTIN = NormaliseID(inv.Buyer.GSTIN)
	if inv.Buyer.GSTIN != "" {
		inv.Buyer.Kind = RecRegistered
	} else if inv.Buyer.Kind == "" || inv.Buyer.Kind == RecRegistered {
		inv.Buyer.Kind = RecUnregistered
	}
	if inv.Buyer.Kind != RecUnregistered || (inv.EcoGoods != "yes" && inv.EcoGoods != "no") {
		inv.EcoGoods = ""
	}
	for i := range inv.Lines {
		l := &inv.Lines[i]
		l.SAC = strings.TrimSpace(l.SAC)
		l.Vehicle = NormaliseID(l.Vehicle)
		if l.Kind == "" {
			l.Kind = LineGTA
		}
	}
}

// Key is what makes an invoice unique on the IRP: the financial year, the
// document type and the document number, for one supplier GSTIN.
func (inv Invoice) Key() string {
	d, err := ParseDay(inv.Date)
	if err != nil {
		return inv.DocType + "/" + inv.No
	}
	return FinancialYear(d) + "/" + inv.DocType + "/" + inv.No
}

// supplyDay is the day whose rules apply: the original invoice's date for a
// credit or debit note that names it, otherwise the document date.
func supplyDay(inv Invoice) time.Time {
	if inv.DocType == "CRN" || inv.DocType == "DBN" {
		if d, err := ParseDay(inv.RefDate); err == nil {
			return d
		}
	}
	return mustDay(inv.Date)
}

// lawIssues finds lines taxed by a rule that was not in force on the day of supply.
// They are errors, except on a credit note, which has to follow the invoice it
// reverses even where that invoice was wrong.
func lawIssues(inv Invoice, tax GTATax) []Issue {
	out := []Issue{}
	add := func(format string, a ...any) {
		level := "error"
		if inv.DocType == "CRN" {
			level = "warn"
		}
		out = append(out, Issue{level, "law", fmt.Sprintf(format, a...)})
	}
	const remedy = "raise a credit note for all of it and issue a new invoice. A debit note for the missing tax alone (section 34(3) CGST Act) cannot be made here, because this tool adds tax to every amount."
	fix := "If your customer already has this invoice, do not change it: " + remedy
	again := func(s string) string { return s + " " + fix }
	if inv.IRN != nil {
		again = func(string) string { return "It has an IRN, so it cannot be changed: " + remedy }
	}
	crn := inv.DocType == "CRN"
	ifYes := " If the answer is yes and your customer already has this invoice, do not change it: " + remedy
	if crn {
		ifYes = ""
	}
	day := supplyDay(inv)
	unregistered := inv.Buyer.GSTIN == "" && inv.Buyer.Kind == RecUnregistered
	ecoTaxed := onOrAfter(day, EcoGoodsTaxedFrom)
	for i, l := range inv.Lines {
		switch {
		case l.Kind == LineGTA && unregistered && ecoTaxed && inv.EcoGoods == "":
			add("Line %d: say whether the goods were sold through an e-commerce operator. From %s that freight is taxed even when the customer is unregistered (Notification 07/2026–Central Tax (Rate)). It is shown as exempt until you answer.%s", i+1, longDay(EcoGoodsTaxedFrom), ifYes)
		case l.Kind == LineGTA && (!unregistered || ecoTaxed && inv.EcoGoods == "yes") && tax.wrongRate(day) && crn:
			add("Line %d gives back tax at %s%%, which was not the rate on the date of the original invoice. That is right only if that invoice charged %s%%.", i+1, tax.ForwardRate, tax.ForwardRate)
		case l.Kind == LineGTA && (!unregistered || ecoTaxed && inv.EcoGoods == "yes") && tax.wrongRate(day) && tax.ForwardRate == gtaHighRateNow:
			add("Line %d charges %s%%, which began on %s: the rate with input tax credit was %s%% for supplies up to %s. %s", i+1, gtaHighRateNow, longDay(GTAHighRateFrom), gtaHighRateBefore, dayBefore(GTAHighRateFrom), again("Save this invoice again to work it out at that rate."))
		case l.Kind == LineGTA && (!unregistered || ecoTaxed && inv.EcoGoods == "yes") && tax.wrongRate(day):
			add("Line %d charges %s%%, which ended on %s: the rate with input tax credit is %s%% for supplies from %s. %s", i+1, gtaHighRateBefore, dayBefore(GTAHighRateFrom), gtaHighRateNow, longDay(GTAHighRateFrom), again("Take the new rate under Settings, then save this invoice again."))
		case l.Kind == LineExempt && (l.Exempt == "carriage-limit" || l.Exempt == "consignee-limit") && onOrAfter(day, SmallLoadsEnded) && crn:
			add("Line %d: the small-consignment exemption ended on %s. This is right only if the original invoice charged no tax.", i+1, dayBefore(SmallLoadsEnded))
		case l.Kind == LineExempt && (l.Exempt == "carriage-limit" || l.Exempt == "consignee-limit") && onOrAfter(day, SmallLoadsEnded):
			add("Line %d: the small-consignment exemption ended on %s (Notification 04/2022–Central Tax (Rate)). Bill it as GTA freight, or choose the exemption for the goods carried. %s", i+1, dayBefore(SmallLoadsEnded), fix)
		}
	}
	return out
}

// gtaTreatment decides how GTA freight is taxed for this invoice.
func gtaTreatment(inv Invoice, tax GTATax) (treatment string, rate Rate, basis string) {
	b := inv.Buyer
	if b.GSTIN == "" && b.Kind == RecUnregistered {
		if inv.EcoGoods == "yes" && onOrAfter(supplyDay(inv), EcoGoodsTaxedFrom) {
			credit, other := "without", ""
			if tax.Option == GTAFCMHigh {
				credit = "with"
				other = " If the job is a delivery service and not freight on your consignment note, the rate is 5% without credit whatever you opted for (Notification 06/2026–Central Tax (Rate)): ask your adviser."
			}
			return "forward", tax.ForwardRate, "The goods were sold through an e-commerce operator, so the exemption for unregistered customers does not apply from " + longDay(EcoGoodsTaxedFrom) +
				" (Notification 07/2026–Central Tax (Rate)). The customer is not on the reverse-charge list, so you charge the tax, at the GTA rate " + credit + " input tax credit." + other + " Check current rules."
		}
		return "exempt", 0, "GTA service to an unregistered person outside the reverse-charge list is exempt (Notification 12/2017–Central Tax (Rate), as amended). Check current rules."
	}
	switch tax.Option {
	case GTAFCMLow:
		return "forward", tax.ForwardRate, "GTA has opted to pay tax itself, at the rate without input tax credit (declaration under Notification 11/2017–Central Tax (Rate), as amended)."
	case GTAFCMHigh:
		return "forward", tax.ForwardRate, "GTA has opted to pay tax itself, at the rate with input tax credit, which is " + gtaHighRateNow.String() + "% for supplies from " + longDay(GTAHighRateFrom) + " and " + gtaHighRateBefore.String() + "% before that (declaration under Notification 11/2017–Central Tax (Rate), as amended)."
	}
	return "rcm", tax.RCMRate, "GTA has not opted for forward charge and the recipient is a " + strings.ToLower(recipientLabels[b.Kind]) +
		": the recipient pays GST under reverse charge (Notification 13/2017–Central Tax (Rate), as amended; section 9(3) CGST Act)."
}

// Compute works out tax, totals, the place of supply, whether an IRN is
// needed and what is wrong with the invoice. asOf is today in IST.
func Compute(inv Invoice, s Supplier, p Params, asOf time.Time) Computed {
	inv.Normalise()
	c := Computed{Lines: []LineTax{}, Issues: []Issue{}}
	bad := func(field, format string, a ...any) {
		c.Issues = append(c.Issues, Issue{"error", field, fmt.Sprintf(format, a...)})
	}
	warn := func(field, format string, a ...any) {
		c.Issues = append(c.Issues, Issue{"warn", field, fmt.Sprintf(format, a...)})
	}

	// Supplier
	supState, err := CheckGSTIN(s.GSTIN)
	if err != nil {
		bad("supplier.gstin", "Your GSTIN: %v", err)
	}
	c.SupplierState = supState
	if strings.TrimSpace(s.LegalName) == "" || strings.TrimSpace(s.Addr1) == "" || strings.TrimSpace(s.Location) == "" {
		bad("supplier", "Your legal name, address and location are needed on every invoice (Settings).")
	}
	if !ValidPIN(s.PIN) {
		bad("supplier.pin", "Your PIN code %q is not six digits.", s.PIN)
	}

	// Document
	switch inv.DocType {
	case "INV":
		c.Title = "Tax invoice"
	case "CRN":
		c.Title = "Credit note"
	case "DBN":
		c.Title = "Debit note"
	default:
		bad("docType", "Document type %q is not INV, CRN or DBN.", inv.DocType)
	}
	if !docNoRE.MatchString(inv.No) {
		bad("no", "Document number %q: the IRP takes up to 16 letters, digits, / and -, not starting with 0, / or -.", inv.No)
	}
	day, err := ParseDay(inv.Date)
	if err != nil {
		bad("date", "%v", err)
	} else {
		c.FY = FinancialYear(day)
		if day.After(asOf) {
			bad("date", "The document date %s is in the future.", inv.Date)
		}
	}
	if inv.DocType == "CRN" || inv.DocType == "DBN" {
		if inv.RefNo == "" || inv.RefDate == "" {
			warn("refNo", "A %s should name the invoice it adjusts, with its date: that date decides the tax rate.", strings.ToLower(c.Title))
		} else if _, err := ParseDay(inv.RefDate); err != nil {
			bad("refDate", "Original invoice date: %v", err)
		}
	}

	c.Schema = p.SchemaVersion(day)
	tax := gtaTaxOn(s, p, supplyDay(inv))
	if inv.GTATax != nil {
		tax = *inv.GTATax
	}
	c.Issues = append(c.Issues, lawIssues(inv, tax)...)

	// Buyer and place of supply (section 12(8) IGST Act for goods transport)
	b := inv.Buyer
	if strings.TrimSpace(b.LegalName) == "" {
		bad("buyer.legalName", "The buyer's legal name is missing.")
	}
	if b.GSTIN != "" {
		st, err := CheckGSTIN(b.GSTIN)
		if err != nil {
			bad("buyer.gstin", "Buyer GSTIN: %v", err)
		}
		if b.GSTIN == NormaliseID(s.GSTIN) {
			bad("buyer.gstin", "The buyer's GSTIN is your own.")
		}
		if b.State != 0 && st != 0 && b.State != st {
			warn("buyer.state", "The buyer's state (%02d) differs from the state in its GSTIN (%02d); the GSTIN's state is used.", b.State, st)
		}
		c.POS = st
		c.POSBasis = "Recipient is registered: place of supply is the recipient's location (section 12(8)(a) IGST Act)."
		if strings.TrimSpace(b.Addr1) == "" || strings.TrimSpace(b.Location) == "" || !ValidPIN(b.PIN) {
			bad("buyer", "The IRP needs the buyer's address, location and a six-digit PIN code.")
		}
	} else {
		c.POS = inv.Handover
		if c.POS == 0 {
			c.POS = supState
		}
		c.POSBasis = "Recipient is unregistered: place of supply is where the goods were handed over for transport (section 12(8)(b) IGST Act)."
		if _, ok := States[c.POS]; !ok && c.POS != 0 {
			bad("handoverState", "State code %02d is not a GST state code.", c.POS)
		}
	}
	c.Intra = c.POS == supState

	// Lines
	if len(inv.Lines) == 0 {
		bad("lines", "The invoice has no lines.")
	}
	var forwardTax Paise
	gtaLines, nonExempt := 0, 0
	for i, l := range inv.Lines {
		f := fmt.Sprintf("lines.%d", i)
		lt := LineTax{Taxable: l.Amount}
		if strings.TrimSpace(l.Description) == "" {
			bad(f, "Line %d has no description.", i+1)
		}
		if l.Amount <= 0 {
			bad(f, "Line %d has no amount.", i+1)
		}
		if !sacRE.MatchString(l.SAC) {
			bad(f, "Line %d: SAC %q is not a services code (99 followed by 2, 4 or 6 digits).", i+1, l.SAC)
		}
		switch l.Kind {
		case LineGTA:
			gtaLines++
			if s.Category != CatGTA {
				warn(f, "Line %d is GTA freight but your business is not set up as a GTA (Settings).", i+1)
			}
			if !strings.HasPrefix(l.SAC, "9965") && !strings.HasPrefix(l.SAC, "9967") {
				warn(f, "Line %d: GTA freight is classified under heading 9965 or 9967; %q is neither.", i+1, l.SAC)
			}
			if strings.TrimSpace(l.CNote) == "" {
				warn(f, "Line %d: a GTA issues a consignment note for each carriage; record its number.", i+1)
			}
			lt.Treatment, lt.Rate, lt.Basis = gtaTreatment(inv, tax)
		case LineTaxable:
			lt.Treatment, lt.Rate = "forward", l.Rate
			lt.Basis = "Forward charge at the rate on the line."
			if l.Rate <= 0 {
				bad(f, "Line %d is taxable but has no rate.", i+1)
			}
		case LineExempt:
			lt.Treatment = "exempt"
			reason, ok := ExemptReasons[l.Exempt]
			if !ok {
				bad(f, "Line %d is exempt but no exemption is chosen.", i+1)
			}
			lt.Basis = reason + " (Notification 12/2017–Central Tax (Rate), as amended). Check current rules."
			if l.Exempt == "carriage-limit" && l.Amount > p.SingleCarriageLimit {
				bad(f, "Line %d: ₹%s is above the single-carriage limit of ₹%s, so it is not exempt.", i+1, l.Amount.Rupees(), p.SingleCarriageLimit.Rupees())
			}
			if l.Exempt == "consignee-limit" && l.Amount > p.SingleConsigneeLimit {
				bad(f, "Line %d: ₹%s is above the single-consignee limit of ₹%s, so it is not exempt.", i+1, l.Amount.Rupees(), p.SingleConsigneeLimit.Rupees())
			}
		default:
			bad(f, "Line %d: kind %q is not gta, taxable or exempt.", i+1, l.Kind)
		}
		if lt.Treatment != "exempt" {
			nonExempt++
			if c.Intra {
				lt.CGST = TaxOn(l.Amount, lt.Rate/2)
				lt.SGST = TaxOn(l.Amount, lt.Rate/2)
			} else {
				lt.IGST = TaxOn(l.Amount, lt.Rate)
			}
		} else {
			lt.Rate = 0
		}
		tax := lt.CGST + lt.SGST + lt.IGST
		lt.Total = l.Amount + tax
		if lt.Treatment == "rcm" {
			c.RCMTax += tax
			c.ReverseCharge = true
		} else {
			forwardTax += tax
		}
		c.Taxable += l.Amount
		c.CGST += lt.CGST
		c.SGST += lt.SGST
		c.IGST += lt.IGST
		c.Lines = append(c.Lines, lt)
	}
	if c.ReverseCharge && nonExempt > 0 {
		for _, lt := range c.Lines {
			if lt.Treatment == "forward" {
				warn("lines", "This invoice mixes reverse-charge GTA freight with forward-charge lines; many businesses bill them separately.")
				break
			}
		}
	}
	c.Total = c.Taxable + c.CGST + c.SGST + c.IGST
	c.Payable = c.Taxable + forwardTax
	c.Words = c.Payable.Words()
	if len(inv.Lines) > 0 && nonExempt == 0 && inv.DocType == "INV" {
		c.Title = "Bill of supply"
	}

	c.Applicability = applicability(inv, s, p, nonExempt, gtaLines)
	if c.Applicability.Status == "mandatory" && p.ReportingWindowDays > 0 && s.AATO >= p.ReportingWindowAATO && !day.IsZero() {
		if age := int(asOf.Sub(day).Hours() / 24); age > p.ReportingWindowDays {
			warn("date", "Dated %d days ago: a business of your turnover must report to the IRP within %d days, so the IRP may refuse it. Check current rules.", age, p.ReportingWindowDays)
		}
	}

	switch {
	case inv.Cancelled != nil:
		c.Status = "cancelled"
	case inv.IRN != nil:
		c.Status = "irn"
	case c.Applicability.Status == "not-applicable":
		c.Status = "no-irn"
	case c.HasErrors():
		c.Status = "draft"
	default:
		c.Status = "ready"
	}
	return c
}

// HasErrors reports whether any issue blocks the IRP payload.
func (c Computed) HasErrors() bool {
	for _, i := range c.Issues {
		if i.Level == "error" {
			return true
		}
	}
	return false
}

func applicability(inv Invoice, s Supplier, p Params, nonExempt, gtaLines int) Applicability {
	a := Applicability{Reasons: []string{}}
	if inv.Buyer.GSTIN == "" {
		a.Status = "not-applicable"
		a.Reasons = append(a.Reasons, "The buyer is not registered: e-invoicing covers supplies to registered persons (B2B), so this invoice needs no IRN.")
		return a
	}
	if nonExempt == 0 && len(inv.Lines) > 0 {
		a.Status = "not-applicable"
		a.Reasons = append(a.Reasons, "Every line is exempt, so this is a bill of supply, which is outside e-invoicing.")
		return a
	}
	if s.Category == CatGTA {
		a.Status = "voluntary"
		a.Reasons = append(a.Reasons, "A goods transport agency supplying services for transport of goods by road in a goods carriage is exempt from e-invoicing whatever its turnover (Notification 13/2020–Central Tax, as amended). An IRN is optional — generate one only if your IRP and your customer accept it.")
		if gtaLines < len(inv.Lines) {
			a.Reasons = append(a.Reasons, "This invoice also carries non-GTA lines. Whether the GTA exemption covers them is a question for your adviser.")
		}
		return a
	}
	if s.AATO > p.EInvoiceThreshold {
		a.Status = "mandatory"
		a.Reasons = append(a.Reasons, fmt.Sprintf("Your aggregate turnover (₹%s) exceeds the e-invoice threshold of ₹%s in a financial year from 2017-18 (rule 48(4) CGST Rules; threshold set by notification). Check current rules.", s.AATO.Rupees(), p.EInvoiceThreshold.Rupees()))
		return a
	}
	a.Status = "voluntary"
	a.Reasons = append(a.Reasons, fmt.Sprintf("Your aggregate turnover (₹%s) does not exceed the e-invoice threshold of ₹%s, so an IRN is not yet required. Check current rules.", s.AATO.Rupees(), p.EInvoiceThreshold.Rupees()))
	return a
}
