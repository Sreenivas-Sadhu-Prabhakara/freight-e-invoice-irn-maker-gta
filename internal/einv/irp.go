package einv

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The IRP's e-invoice JSON, FORM GST INV-01, schema version 1.1 or 1.2 by date, restricted to the
// fields a domestic B2B freight invoice uses. Amounts are json.Number built
// from paise so no float ever sits between the invoice and the payload.

type Payload struct {
	Version    string   `json:"Version"`
	TranDtls   TranDtls `json:"TranDtls"`
	DocDtls    DocDtls  `json:"DocDtls"`
	SellerDtls Party    `json:"SellerDtls"`
	BuyerDtls  Party    `json:"BuyerDtls"`
	ItemList   []Item   `json:"ItemList"`
	ValDtls    ValDtls  `json:"ValDtls"`
	RefDtls    *RefDtls `json:"RefDtls,omitempty"`
}

type TranDtls struct {
	TaxSch      string `json:"TaxSch"`
	SupTyp      string `json:"SupTyp"`
	RegRev      string `json:"RegRev"`
	IgstOnIntra string `json:"IgstOnIntra"`
}

type DocDtls struct {
	Typ string `json:"Typ"`
	No  string `json:"No"`
	Dt  string `json:"Dt"`
}

type Party struct {
	Gstin string `json:"Gstin"`
	LglNm string `json:"LglNm"`
	TrdNm string `json:"TrdNm,omitempty"`
	Pos   string `json:"Pos,omitempty"`
	Addr1 string `json:"Addr1"`
	Addr2 string `json:"Addr2,omitempty"`
	Loc   string `json:"Loc"`
	Pin   int    `json:"Pin"`
	Stcd  string `json:"Stcd"`
	Ph    string `json:"Ph,omitempty"`
	Em    string `json:"Em,omitempty"`
}

type Item struct {
	SlNo       string      `json:"SlNo"`
	PrdDesc    string      `json:"PrdDesc"`
	IsServc    string      `json:"IsServc"`
	HsnCd      string      `json:"HsnCd"`
	Qty        json.Number `json:"Qty"`
	Unit       string      `json:"Unit"`
	UnitPrice  json.Number `json:"UnitPrice"`
	TotAmt     json.Number `json:"TotAmt"`
	Discount   json.Number `json:"Discount"`
	AssAmt     json.Number `json:"AssAmt"`
	GstRt      json.Number `json:"GstRt"`
	IgstAmt    json.Number `json:"IgstAmt"`
	CgstAmt    json.Number `json:"CgstAmt"`
	SgstAmt    json.Number `json:"SgstAmt"`
	CesRt      json.Number `json:"CesRt"`
	CesAmt     json.Number `json:"CesAmt"`
	OthChrg    json.Number `json:"OthChrg"`
	TotItemVal json.Number `json:"TotItemVal"`
}

type ValDtls struct {
	AssVal    json.Number `json:"AssVal"`
	CgstVal   json.Number `json:"CgstVal"`
	SgstVal   json.Number `json:"SgstVal"`
	IgstVal   json.Number `json:"IgstVal"`
	CesVal    json.Number `json:"CesVal"`
	StCesVal  json.Number `json:"StCesVal"`
	Discount  json.Number `json:"Discount"`
	OthChrg   json.Number `json:"OthChrg"`
	RndOffAmt json.Number `json:"RndOffAmt"`
	TotInvVal json.Number `json:"TotInvVal"`
}

type RefDtls struct {
	InvRm       string        `json:"InvRm"`
	PrecDocDtls []PrecDocDtls `json:"PrecDocDtls"`
}

type PrecDocDtls struct {
	InvNo string `json:"InvNo"`
	InvDt string `json:"InvDt"`
}

// IRPDate turns YYYY-MM-DD into the IRP's DD/MM/YYYY.
func IRPDate(day string) string {
	d, err := ParseDay(day)
	if err != nil {
		return day
	}
	return d.Format("02/01/2006")
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// LineDescription is the line's description with its consignment note,
// vehicle and route appended, as it goes to the IRP and onto the invoice.
func LineDescription(l Line) string {
	parts := []string{strings.TrimSpace(l.Description)}
	if l.CNote != "" {
		parts = append(parts, "CN "+strings.TrimSpace(l.CNote))
	}
	if l.Vehicle != "" {
		parts = append(parts, "Veh "+l.Vehicle)
	}
	if l.From != "" || l.To != "" {
		parts = append(parts, strings.TrimSpace(l.From)+" to "+strings.TrimSpace(l.To))
	}
	return strings.Join(parts, " · ")
}

// BuildPayload shapes the IRP request for an invoice that has no errors.
func BuildPayload(inv Invoice, s Supplier, p Params, c Computed) (Payload, error) {
	inv.Normalise()
	if c.HasErrors() {
		return Payload{}, errors.New("fix the errors on this invoice before making its IRP file")
	}
	if c.Applicability.Status == "not-applicable" {
		return Payload{}, errors.New(strings.Join(c.Applicability.Reasons, " "))
	}
	regRev := "N"
	if c.ReverseCharge {
		regRev = "Y"
	}
	pin := func(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
	st := func(n int) string { return fmt.Sprintf("%02d", n) }
	b := inv.Buyer
	buyerState, _ := CheckGSTIN(b.GSTIN)
	out := Payload{
		Version:  c.Schema,
		TranDtls: TranDtls{TaxSch: "GST", SupTyp: "B2B", RegRev: regRev, IgstOnIntra: "N"},
		DocDtls:  DocDtls{Typ: inv.DocType, No: inv.No, Dt: IRPDate(inv.Date)},
		SellerDtls: Party{
			Gstin: NormaliseID(s.GSTIN), LglNm: clip(s.LegalName, 100), TrdNm: clip(s.TradeName, 100),
			Addr1: clip(s.Addr1, 100), Addr2: clip(s.Addr2, 100), Loc: clip(s.Location, 50),
			Pin: pin(s.PIN), Stcd: st(c.SupplierState), Ph: digits(s.Phone), Em: strings.TrimSpace(s.Email),
		},
		BuyerDtls: Party{
			Gstin: b.GSTIN, LglNm: clip(b.LegalName, 100), TrdNm: clip(b.TradeName, 100), Pos: st(c.POS),
			Addr1: clip(b.Addr1, 100), Addr2: clip(b.Addr2, 100), Loc: clip(b.Location, 50),
			Pin: pin(b.PIN), Stcd: st(buyerState), Ph: digits(b.Phone), Em: strings.TrimSpace(b.Email),
		},
		ItemList: []Item{},
	}
	zero := Paise(0).Number()
	for i, l := range inv.Lines {
		lt := c.Lines[i]
		out.ItemList = append(out.ItemList, Item{
			SlNo: strconv.Itoa(i + 1), PrdDesc: clip(LineDescription(l), 300), IsServc: "Y", HsnCd: l.SAC,
			Qty: "1", Unit: "OTH", UnitPrice: l.Amount.Number(), TotAmt: l.Amount.Number(), Discount: zero,
			AssAmt: l.Amount.Number(), GstRt: lt.Rate.Number(),
			IgstAmt: lt.IGST.Number(), CgstAmt: lt.CGST.Number(), SgstAmt: lt.SGST.Number(),
			CesRt: "0", CesAmt: zero, OthChrg: zero, TotItemVal: lt.Total.Number(),
		})
	}
	out.ValDtls = ValDtls{
		AssVal: c.Taxable.Number(), CgstVal: c.CGST.Number(), SgstVal: c.SGST.Number(), IgstVal: c.IGST.Number(),
		CesVal: zero, StCesVal: zero, Discount: zero, OthChrg: zero, RndOffAmt: zero, TotInvVal: c.Total.Number(),
	}
	if (inv.DocType == "CRN" || inv.DocType == "DBN") && inv.RefNo != "" {
		out.RefDtls = &RefDtls{
			InvRm:       clip("Against invoice "+inv.RefNo, 100),
			PrecDocDtls: []PrecDocDtls{{InvNo: strings.ToUpper(strings.TrimSpace(inv.RefNo)), InvDt: IRPDate(inv.RefDate)}},
		}
	}
	return out, nil
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// MainSAC is the SAC of the line with the highest taxable value, which is the
// MainHsnCode the IRP writes into the signed QR.
func MainSAC(inv Invoice) string {
	lines := append([]Line(nil), inv.Lines...)
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Amount > lines[j].Amount })
	if len(lines) == 0 {
		return ""
	}
	return lines[0].SAC
}
