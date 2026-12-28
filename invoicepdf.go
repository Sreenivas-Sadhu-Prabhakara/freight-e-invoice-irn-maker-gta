package main

import (
	"fmt"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/freight-e-invoice-irn-maker-gta/internal/einv"
	"github.com/sreenivas-sadhu-prabhakara/freight-e-invoice-irn-maker-gta/internal/pdf"
	"github.com/sreenivas-sadhu-prabhakara/freight-e-invoice-irn-maker-gta/internal/qr"
)

const (
	left   = 40.0
	right  = pdf.PageW - 40
	bottom = pdf.PageH - 60
)

// InvoicePDF prints an invoice on A4: supplier, IRN block and signed QR code,
// buyer, lines, tax, the reverse-charge declaration and the amount in words.
func InvoicePDF(inv einv.Invoice, s einv.Supplier, c einv.Computed) ([]byte, error) {
	d := pdf.New()
	y := 52.0
	H, B, C := pdf.Helvetica, pdf.HelveticaBold, pdf.Courier
	text := func(x float64, size float64, f pdf.Font, str string) { d.Text(x, y, size, f, str) }
	next := func(dy float64) {
		y += dy
		if y > bottom {
			d.AddPage()
			y = 52
		}
	}

	// Signed QR, top right.
	const qrBox = 118.0
	if inv.IRN != nil {
		code, err := qr.Encode([]byte(inv.IRN.SignedQRCode))
		if err != nil {
			return nil, err
		}
		drawQR(d, code, right-qrBox, 34, qrBox)
	}

	// Supplier
	text(left, 15, B, s.LegalName)
	next(14)
	if s.TradeName != "" {
		text(left, 9, H, s.TradeName)
		next(12)
	}
	for _, l := range []string{join(", ", s.Addr1, s.Addr2), join(" ", s.Location, s.PIN), "GSTIN " + s.GSTIN + "   State " + stateName(c.SupplierState), join("   ", s.Phone, s.Email)} {
		if strings.TrimSpace(l) != "" {
			text(left, 9, H, l)
			next(12)
		}
	}
	y = max(y, 34+qrBox) + 14

	// Title and IRN block
	title := strings.ToUpper(c.Title)
	text(left, 15, B, title)
	if inv.Cancelled != nil {
		d.TextRight(right, y, 13, B, "IRN CANCELLED")
	}
	next(18)
	if inv.IRN != nil {
		text(left, 8, B, "IRN")
		text(left+42, 8, C, inv.IRN.Irn)
		next(11)
		text(left, 8, B, "Ack No")
		text(left+42, 8, C, inv.IRN.AckNo)
		text(left+200, 8, B, "Ack Date")
		text(left+245, 8, C, inv.IRN.AckDt)
		next(11)
		if inv.Cancelled != nil {
			text(left, 8, H, fmt.Sprintf("Cancelled on the IRP %s: %s (%s)", inv.Cancelled.At, einv.CancelReasons[inv.Cancelled.Reason], inv.Cancelled.Remark))
			next(11)
		}
	} else {
		note := "No IRN attached."
		switch c.Applicability.Status {
		case "not-applicable":
			note = "No IRN: " + c.Applicability.Reasons[0]
		case "voluntary":
			note = "No IRN: e-invoicing is not mandatory for this invoice."
		case "mandatory":
			note = "DRAFT - e-invoicing is mandatory and no IRN is attached. Not a valid tax invoice until reported to the IRP."
		}
		// An invoice the tool rejects (often one saved under a rule since ended) must not print as one to send.
		for _, is := range c.Issues {
			if is.Level == "error" {
				note += " DRAFT - not to be issued: " + is.Msg
				break
			}
		}
		for _, l := range pdf.Wrap(H, 8, right-left, note) {
			text(left, 8, H, l)
			next(10)
		}
	}
	next(6)
	d.Gray(0.6)
	d.Line(left, y, right, y, 0.6)
	d.Gray(0)
	next(16)

	// Document and buyer, two columns
	top := y
	kv := func(x float64, k, v string) {
		text(x, 8.5, B, k)
		text(x+80, 8.5, H, v)
		next(12)
	}
	kv(left, "Number", inv.No)
	kv(left, "Date", einv.IRPDate(inv.Date))
	kv(left, "Place of supply", stateName(c.POS))
	rc := "No"
	if c.ReverseCharge {
		rc = "Yes"
	}
	kv(left, "Reverse charge", rc)
	if inv.RefNo != "" {
		kv(left, "Against invoice", inv.RefNo+"  "+einv.IRPDate(inv.RefDate))
	}
	colEnd := y
	y = top
	bx := left + 270
	text(bx, 8.5, B, "Bill to")
	next(12)
	text(bx, 9.5, B, inv.Buyer.LegalName)
	next(12)
	for _, l := range []string{join(", ", inv.Buyer.Addr1, inv.Buyer.Addr2), join(" ", inv.Buyer.Location, inv.Buyer.PIN)} {
		if strings.TrimSpace(l) != "" {
			text(bx, 8.5, H, l)
			next(11)
		}
	}
	if inv.Buyer.GSTIN != "" {
		text(bx, 8.5, H, "GSTIN "+inv.Buyer.GSTIN)
	} else {
		text(bx, 8.5, H, "Unregistered ("+string(inv.Buyer.Kind)+")")
	}
	next(11)
	y = max(y, colEnd) + 10

	// Lines
	cols := struct{ no, desc, sac, taxable, rate, tax, total float64 }{left + 4, left + 22, 300, 395, 432, 495, right - 4}
	d.Gray(0.92)
	d.Rect(left, y-11, right-left, 16, true)
	d.Gray(0)
	text(cols.no, 8, B, "#")
	text(cols.desc, 8, B, "Description")
	text(cols.sac, 8, B, "SAC")
	d.TextRight(cols.taxable, y, 8, B, "Taxable")
	d.TextRight(cols.rate, y, 8, B, "Rate")
	taxHead := "IGST"
	if c.Intra {
		taxHead = "CGST+SGST"
	}
	d.TextRight(cols.tax, y, 8, B, taxHead)
	d.TextRight(cols.total, y, 8, B, "Total")
	next(18)
	for i, l := range inv.Lines {
		lt := c.Lines[i]
		rate := lt.Rate.String() + "%"
		switch lt.Treatment {
		case "exempt":
			rate = "Exempt"
		case "rcm":
			rate += " RCM"
		}
		desc := pdf.Wrap(H, 8, cols.sac-cols.desc-8, einv.LineDescription(l))
		text(cols.no, 8, H, fmt.Sprint(i+1))
		text(cols.sac, 8, H, l.SAC)
		d.TextRight(cols.taxable, y, 8, C, money(lt.Taxable))
		d.TextRight(cols.rate, y, 8, H, rate)
		d.TextRight(cols.tax, y, 8, C, money(lt.CGST+lt.SGST+lt.IGST))
		d.TextRight(cols.total, y, 8, C, money(lt.Total))
		for _, dl := range desc {
			text(cols.desc, 8, H, dl)
			next(10)
		}
		next(4)
		d.Gray(0.85)
		d.Line(left, y-8, right, y-8, 0.4)
		d.Gray(0)
	}
	next(6)

	// Totals
	tx := right - 200
	sum := func(k string, v einv.Paise, f pdf.Font) {
		text(tx, 9, f, k)
		d.TextRight(right-4, y, 9, C, money(v))
		next(13)
	}
	sum("Taxable value", c.Taxable, H)
	if c.Intra {
		sum("CGST", c.CGST, H)
		sum("SGST", c.SGST, H)
	} else {
		sum("IGST", c.IGST, H)
	}
	if c.ReverseCharge {
		sum("Tax payable by recipient (RCM)", c.RCMTax, H)
		sum("Amount payable to us", c.Payable, B)
	} else {
		sum("Invoice value", c.Total, B)
	}
	next(4)
	for _, l := range pdf.Wrap(H, 8.5, right-left, "In words: "+c.Words) {
		text(left, 8.5, H, l)
		next(11)
	}
	next(6)

	// Declarations and notes
	var notes []string
	if c.ReverseCharge {
		notes = append(notes, fmt.Sprintf("GST of Rs. %s on GTA services on this invoice is payable by the recipient under reverse charge (section 9(3) CGST Act). The supplier has not charged it and it is not included in the amount payable.", c.RCMTax.Rupees()))
	}
	for i, lt := range c.Lines {
		if lt.Treatment == "exempt" {
			notes = append(notes, fmt.Sprintf("Line %d: %s", i+1, lt.Basis))
		}
	}
	if inv.IRN != nil {
		notes = append(notes, "Signed QR: "+inv.IRN.Signature+".")
	}
	if inv.Notes != "" {
		notes = append(notes, inv.Notes)
	}
	if s.PaymentNote != "" {
		notes = append(notes, s.PaymentNote)
	}
	for _, n := range notes {
		for _, l := range pdf.Wrap(H, 8, right-left, n) {
			text(left, 8, H, l)
			next(10)
		}
		next(3)
	}
	next(24)
	d.TextRight(right, y, 9, B, "For "+s.LegalName)
	next(30)
	d.TextRight(right, y, 8, H, "Authorised signatory")
	return d.Bytes(), nil
}

// drawQR draws the symbol with a four-module quiet zone into a square box,
// merging horizontal runs so the page stays small.
func drawQR(d *pdf.Doc, code *qr.Code, x, y, box float64) {
	m := box / float64(code.Size+8)
	for row := 0; row < code.Size; row++ {
		for col := 0; col < code.Size; {
			if !code.Dark(col, row) {
				col++
				continue
			}
			start := col
			for col < code.Size && code.Dark(col, row) {
				col++
			}
			d.Rect(x+float64(start+4)*m, y+float64(row+4)*m, float64(col-start)*m, m, true)
		}
	}
}

func money(p einv.Paise) string {
	s := p.Rupees()
	whole, frac, _ := strings.Cut(s, ".")
	neg := strings.HasPrefix(whole, "-")
	whole = strings.TrimPrefix(whole, "-")
	// Indian grouping: last three digits, then pairs.
	if len(whole) > 3 {
		head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		parts = append([]string{head}, parts...)
		whole = strings.Join(parts, ",") + "," + tail
	}
	if neg {
		whole = "-" + whole
	}
	return whole + "." + frac
}

func stateName(code int) string {
	if n, ok := einv.States[code]; ok {
		return fmt.Sprintf("%s (%02d)", n, code)
	}
	return fmt.Sprintf("%02d", code)
}

func join(sep string, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, sep)
}
