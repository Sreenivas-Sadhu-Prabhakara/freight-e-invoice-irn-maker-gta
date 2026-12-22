package einv

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Register is everything the tool keeps: the supplier's details, the figures
// in force and the invoices.
type Register struct {
	Supplier Supplier  `json:"supplier"`
	Params   Params    `json:"params"`
	Invoices []Invoice `json:"invoices"`
}

// New starts an empty register with the shipped figures.
func New() *Register {
	return &Register{Supplier: Supplier{Category: CatGTA, GTAOption: GTANotOpted}, Params: DefaultParams(), Invoices: []Invoice{}}
}

// Normalise fills anything a hand-edited or older data file left out.
func (r *Register) Normalise() {
	if r.Invoices == nil {
		r.Invoices = []Invoice{}
	}
	if r.Supplier.Category == "" {
		r.Supplier.Category = CatGTA
	}
	if r.Supplier.GTAOption == "" {
		r.Supplier.GTAOption = GTANotOpted
	}
	d := DefaultParams()
	if r.Params.GTARCMRate == 0 {
		r.Params.GTARCMRate = d.GTARCMRate
	}
	if r.Params.GTAForwardLowRate == 0 {
		r.Params.GTAForwardLowRate = d.GTAForwardLowRate
	}
	if r.Params.GTAForwardHighRate == 0 {
		r.Params.GTAForwardHighRate = d.GTAForwardHighRate
	}
	if r.Params.IRPSchema12From == "" {
		r.Params.IRPSchema12From = d.IRPSchema12From
	}
	for i := range r.Invoices {
		r.Invoices[i].Normalise()
		r.Invoices[i].ID = r.Invoices[i].Key()
		// Files from before GTATax was kept: every invoice was worked out with
		// the saved figures whatever its date, so that is what it keeps.
		if r.Invoices[i].GTATax == nil {
			t := gtaTaxOn(r.Supplier, r.Params, time.Time{})
			r.Invoices[i].GTATax = &t
		}
	}
}

// SetSupplier validates and saves the supplier's details. It refuses to change
// the GSTIN once any invoice carries an IRN, because those IRNs were issued to
// the old one.
func (r *Register) SetSupplier(s Supplier) error {
	s.GSTIN = NormaliseID(s.GSTIN)
	if s.GSTIN != "" {
		if _, err := CheckGSTIN(s.GSTIN); err != nil {
			return err
		}
	}
	switch s.Category {
	case CatGTA, CatForwarder, Cat3PL, CatOther:
	default:
		return fmt.Errorf("business type %q is not one this tool knows", s.Category)
	}
	switch s.GTAOption {
	case GTANotOpted, GTAFCMLow, GTAFCMHigh:
	case "":
		s.GTAOption = GTANotOpted
	default:
		return fmt.Errorf("GTA option %q is not rcm, fcm5 or fcm12", s.GTAOption)
	}
	if s.AATO < 0 {
		return errors.New("turnover cannot be negative")
	}
	if s.GSTIN != r.Supplier.GSTIN {
		for _, inv := range r.Invoices {
			if inv.IRN != nil {
				return fmt.Errorf("%s already has an IRN issued to %s; the GSTIN cannot change under it", inv.No, r.Supplier.GSTIN)
			}
		}
	}
	r.Supplier = s
	return nil
}

func (r *Register) find(id string) int {
	for i := range r.Invoices {
		if r.Invoices[i].ID == id {
			return i
		}
	}
	return -1
}

// Get returns a copy of the invoice with that ID.
func (r *Register) Get(id string) (Invoice, bool) {
	if i := r.find(id); i >= 0 {
		return r.Invoices[i], true
	}
	return Invoice{}, false
}

// original finds the invoice that a credit or debit note names, by number and date.
func (r *Register) original(inv Invoice) *Invoice {
	for i, o := range r.Invoices {
		if o.DocType == "INV" && strings.EqualFold(o.No, strings.TrimSpace(inv.RefNo)) && o.Date == inv.RefDate {
			return &r.Invoices[i]
		}
	}
	return nil
}

// taxFor is the GTA option and rates an invoice gets if it is saved now. A
// credit or debit note follows the original invoice when that is on the
// register; only a debit note against a wrongly rated one takes the right rate.
func (r *Register) taxFor(inv Invoice) GTATax {
	if inv.DocType == "CRN" || inv.DocType == "DBN" {
		if o := r.original(inv); o != nil && o.GTATax != nil && !(inv.DocType == "DBN" && o.GTATax.wrongRate(supplyDay(*o))) {
			return *o.GTATax
		}
	}
	return gtaTaxOn(r.Supplier, r.Params, supplyDay(inv))
}

// Put saves an invoice. inv.ID is the invoice being edited ("" for a new
// one). The IRP issues one IRN per supplier, financial year, document type
// and number, so the register refuses a second invoice under the same key,
// and refuses any edit to an invoice that already has an IRN.
func (r *Register) Put(inv Invoice) (Invoice, error) {
	inv.Normalise()
	if inv.No == "" {
		return Invoice{}, errors.New("an invoice needs a number")
	}
	if _, err := ParseDay(inv.Date); err != nil {
		return Invoice{}, err
	}
	old := -1
	if inv.ID != "" {
		if old = r.find(inv.ID); old < 0 {
			return Invoice{}, fmt.Errorf("no invoice %s to edit", inv.ID)
		}
		if r.Invoices[old].IRN != nil {
			return Invoice{}, errors.New("this invoice has an IRN and cannot be changed; the IRP allows no amendment — cancel the IRN within the window and issue a new number, or raise a credit or debit note")
		}
	}
	key := inv.Key()
	if clash := r.find(key); clash >= 0 && clash != old {
		if r.Invoices[clash].IRN != nil {
			return Invoice{}, fmt.Errorf("%s %s in %s already has an IRN; the IRP will not issue a second IRN for the same number, even after cancellation", inv.DocType, inv.No, FinancialYear(mustDay(inv.Date)))
		}
		return Invoice{}, fmt.Errorf("%s %s already exists in %s", inv.DocType, inv.No, FinancialYear(mustDay(inv.Date)))
	}
	tax := r.taxFor(inv)
	for _, is := range lawIssues(inv, tax) {
		if is.Level == "error" {
			return Invoice{}, errors.New(is.Msg)
		}
	}
	inv.ID = key
	inv.GTATax = &tax
	inv.IRN, inv.Cancelled = nil, nil
	if old >= 0 {
		r.Invoices[old] = inv
	} else {
		r.Invoices = append(r.Invoices, inv)
	}
	return inv, nil
}

func mustDay(s string) time.Time {
	d, _ := ParseDay(s)
	return d
}

// Remove deletes a draft. An invoice with an IRN stays on the register, even
// once cancelled, because its number can never be used again.
func (r *Register) Remove(id string) error {
	i := r.find(id)
	if i < 0 {
		return fmt.Errorf("no invoice %s", id)
	}
	if r.Invoices[i].IRN != nil {
		return errors.New("an invoice with an IRN is kept on the register; cancel the IRN instead")
	}
	r.Invoices = append(r.Invoices[:i], r.Invoices[i+1:]...)
	return nil
}

// Compute works out one invoice against the register's supplier and figures.
// A saved invoice keeps the tax it was saved with; a new one gets today's.
func (r *Register) Compute(inv Invoice, asOf time.Time) Computed {
	inv.Normalise()
	now := r.taxFor(inv)
	saved := inv.GTATax
	if saved == nil {
		inv.GTATax = &now
	}
	c := Compute(inv, r.Supplier, r.Params, asOf)
	freight := false
	for _, l := range inv.Lines {
		freight = freight || l.Kind == LineGTA
	}
	if !freight || inv.IRN != nil {
		return c
	}
	if saved != nil && *saved != now && !saved.wrongRate(supplyDay(inv)) {
		c.Issues = append(c.Issues, Issue{"warn", "gtaTax", "The GTA option or rates in your settings have changed since this was saved. It keeps the tax it was saved with; to work it out again, save it again."})
	}
	if (inv.DocType == "CRN" || inv.DocType == "DBN") && inv.RefNo != "" && inv.RefDate != "" && r.original(inv) == nil {
		c.Issues = append(c.Issues, Issue{"warn", "refNo", fmt.Sprintf("No invoice %s dated %s is in this register, so the tax is worked out from your settings for that date. Check the number and the date, and that the invoice charged the same.", strings.ToUpper(strings.TrimSpace(inv.RefNo)), IRPDate(inv.RefDate))})
	}
	return c
}

// Payload builds the IRP request for one invoice.
func (r *Register) Payload(id string, asOf time.Time) (Payload, error) {
	inv, ok := r.Get(id)
	if !ok {
		return Payload{}, fmt.Errorf("no invoice %s", id)
	}
	if inv.IRN != nil {
		return Payload{}, errors.New("this invoice already has an IRN")
	}
	return BuildPayload(inv, r.Supplier, r.Params, r.Compute(inv, asOf))
}

// AttachIRN takes the IRP's reply for an invoice, checks that the signed QR
// certifies this invoice and, when the IRP key is on file, that the IRP
// signed it, and keeps the IRN, the acknowledgement and the signed QR.
func (r *Register) AttachIRN(id, raw string, now time.Time) (Invoice, []Issue, error) {
	i := r.find(id)
	if i < 0 {
		return Invoice{}, nil, fmt.Errorf("no invoice %s", id)
	}
	inv := r.Invoices[i]
	if inv.IRN != nil {
		return Invoice{}, nil, errors.New("this invoice already has an IRN")
	}
	resp, err := ParseResponse(raw)
	if err != nil {
		return Invoice{}, nil, err
	}
	for j, other := range r.Invoices {
		if j != i && other.IRN != nil && other.IRN.Irn == resp.Irn {
			return Invoice{}, nil, fmt.Errorf("that IRN is already attached to %s %s", other.DocType, other.No)
		}
	}
	q, err := DecodeSignedQR(resp.SignedQRCode)
	if err != nil {
		return Invoice{}, nil, err
	}
	c := r.Compute(inv, now)
	issues := CrossCheck(inv, r.Supplier, c, resp, q)
	for _, is := range issues {
		if is.Level == "error" {
			return Invoice{}, issues, errors.New("the signed QR does not certify this invoice: " + is.Msg)
		}
	}
	rec := &IRNRecord{
		Irn: resp.Irn, AckNo: resp.AckNo, AckDt: resp.AckDt, SignedQRCode: resp.SignedQRCode,
		SignedInvoice: resp.SignedInvoice, AttachedAt: now.In(IST).Format(AckLayout),
	}
	if strings.TrimSpace(r.Params.IRPPublicKeyPEM) == "" {
		rec.Signature = "not verified: add the IRP public key under Settings to verify signatures"
	} else {
		key, err := ParsePublicKey(r.Params.IRPPublicKeyPEM)
		if err != nil {
			return Invoice{}, issues, err
		}
		if err := VerifyRS256(resp.SignedQRCode, key); err != nil {
			return Invoice{}, issues, err
		}
		rec.Signature = "verified against the IRP key on file"
	}
	for _, is := range issues {
		rec.Notes = append(rec.Notes, is.Msg)
	}
	r.Invoices[i].IRN = rec
	return r.Invoices[i], issues, nil
}

// CancelDeadline is the last moment the IRP accepts a cancellation.
func (r *Register) CancelDeadline(inv Invoice) (time.Time, bool) {
	if inv.IRN == nil {
		return time.Time{}, false
	}
	ack, err := time.ParseInLocation(AckLayout, inv.IRN.AckDt, IST)
	if err != nil {
		return time.Time{}, false
	}
	return ack.Add(time.Duration(r.Params.CancelWindowHours) * time.Hour), true
}

// Cancel records that the IRN was cancelled on the IRP. It refuses past the
// window, because the IRP will too: after that the remedy is a credit note.
func (r *Register) Cancel(id string, reason int, remark string, now time.Time) (Invoice, error) {
	i := r.find(id)
	if i < 0 {
		return Invoice{}, fmt.Errorf("no invoice %s", id)
	}
	inv := r.Invoices[i]
	if inv.IRN == nil {
		return Invoice{}, errors.New("this invoice has no IRN to cancel; delete the draft instead")
	}
	if inv.Cancelled != nil {
		return Invoice{}, errors.New("this IRN is already cancelled")
	}
	if _, ok := CancelReasons[reason]; !ok {
		return Invoice{}, errors.New("choose a cancellation reason: 1 duplicate, 2 data entry mistake, 3 order cancelled, 4 others")
	}
	remark = strings.TrimSpace(remark)
	if remark == "" {
		return Invoice{}, errors.New("the IRP asks for a cancellation remark")
	}
	if len([]rune(remark)) > 100 {
		return Invoice{}, errors.New("keep the remark to 100 characters")
	}
	if deadline, ok := r.CancelDeadline(inv); ok && now.After(deadline) {
		return Invoice{}, fmt.Errorf("the IRP only cancels within %d hours of the acknowledgement (until %s); issue a credit note instead", r.Params.CancelWindowHours, deadline.Format(AckLayout))
	}
	r.Invoices[i].Cancelled = &Cancellation{Reason: reason, Remark: remark, At: now.In(IST).Format(AckLayout)}
	return r.Invoices[i], nil
}

// Summary is one row of the invoice list.
type Summary struct {
	ID            string `json:"id"`
	DocType       string `json:"docType"`
	No            string `json:"no"`
	Date          string `json:"date"`
	Buyer         string `json:"buyer"`
	Total         Paise  `json:"total"`
	Payable       Paise  `json:"payable"`
	ReverseCharge bool   `json:"reverseCharge"`
	Status        string `json:"status"`
	Applicability string `json:"applicability"`
	Errors        int    `json:"errors"`
	Law           bool   `json:"law"` // taxed by a rule not in force on its date
}

// List summarises every invoice, newest first.
func (r *Register) List(asOf time.Time) []Summary {
	out := []Summary{}
	for _, inv := range r.Invoices {
		c := r.Compute(inv, asOf)
		n, law := 0, false
		for _, is := range c.Issues {
			if is.Level == "error" {
				n++
				law = law || is.Field == "law" && inv.Cancelled == nil
			}
		}
		out = append(out, Summary{
			ID: inv.ID, DocType: inv.DocType, No: inv.No, Date: inv.Date, Buyer: inv.Buyer.LegalName,
			Total: c.Total, Payable: c.Payable, ReverseCharge: c.ReverseCharge, Status: c.Status,
			Applicability: c.Applicability.Status, Errors: n, Law: law,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date > out[j].Date
		}
		return out[i].No > out[j].No
	})
	return out
}
