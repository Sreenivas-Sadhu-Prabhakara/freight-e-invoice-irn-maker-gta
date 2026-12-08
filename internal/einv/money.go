// Package einv holds the pure logic of the freight e-invoice tool: deciding how
// GST falls on a freight invoice (forward charge, the GTA reverse charge or an
// exemption), whether the invoice needs an IRN at all, shaping the IRP's JSON
// schema, and checking the IRP's signed reply against the invoice it was for.
// Nothing here touches the network or the disk.
package einv

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Paise is money in paise. Every amount in the tool is an integer count of
// paise so that totals and tax never pick up binary floating-point error.
type Paise int64

// ParsePaise reads a rupee amount such as "1,23,456.7" or "₹ 500" into paise.
// More than two decimal places is refused rather than rounded: an invoice
// value is already in paise and a third digit is a typing mistake.
func ParsePaise(raw string) (Paise, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	s = strings.TrimPrefix(s, "Rs.")
	s = strings.TrimPrefix(s, "Rs")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative; an invoice value cannot be", raw)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("%q is not an amount in rupees and paise", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1e13 {
		return 0, fmt.Errorf("%q is not an amount in rupees", raw)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount in rupees and paise", raw)
	}
	return Paise(w*100 + f), nil
}

// Rupees formats paise as a plain decimal with two places, "12345.60".
func (p Paise) Rupees() string {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Sprintf("%s%d.%02d", sign, p/100, p%100)
}

// Number is the amount as a JSON number with exactly two decimals, built from
// the integer so no float ever sits between the invoice and the payload.
func (p Paise) Number() json.Number { return json.Number(p.Rupees()) }

// Rate is a tax rate in thousandths of a per cent: 18% is 18000, 0.25% is
// 250 and the 0.125% half of it is 125. Integer, so halving a GST rate into
// its CGST and SGST shares is exact.
type Rate int64

// ParseRate reads "18", "18%" or "0.25" into a Rate.
func ParseRate(raw string) (Rate, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" {
		return 0, nil
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && (len(frac) == 0 || len(frac) > 3) {
		return 0, fmt.Errorf("%q is not a rate this tool can hold exactly", raw)
	}
	for len(frac) < 3 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w < 0 || w > 100 {
		return 0, fmt.Errorf("%q is not a percentage between 0 and 100", raw)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("%q is not a percentage", raw)
	}
	r := Rate(w*1000 + f)
	if r > 100000 {
		return 0, fmt.Errorf("%q is more than 100 per cent", raw)
	}
	return r, nil
}

// String formats the rate without trailing zeros: "18", "0.25", "1.5".
func (r Rate) String() string {
	s := fmt.Sprintf("%d.%03d", r/1000, r%1000)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// Number is the rate as a JSON number.
func (r Rate) Number() json.Number { return json.Number(r.String()) }

// TaxOn is the tax at rate r on base, rounded half up to the nearest paisa.
func TaxOn(base Paise, r Rate) Paise {
	if base <= 0 || r <= 0 {
		return 0
	}
	n := int64(base) * int64(r)
	return Paise((n + 50000) / 100000)
}

var ones = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten",
	"Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
var tens = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}

func below100(n int64) string {
	if n < 20 {
		return ones[n]
	}
	if n%10 == 0 {
		return tens[n/10]
	}
	return tens[n/10] + " " + ones[n%10]
}

func below1000(n int64) string {
	switch {
	case n == 0:
		return ""
	case n < 100:
		return below100(n)
	case n%100 == 0:
		return ones[n/100] + " Hundred"
	default:
		return ones[n/100] + " Hundred " + below100(n%100)
	}
}

// indian spells n in the Indian system: crore, lakh, thousand, hundred.
func indian(n int64) string {
	if n == 0 {
		return "Zero"
	}
	var parts []string
	if n >= 10000000 {
		parts = append(parts, indian(n/10000000)+" Crore")
		n %= 10000000
	}
	for _, u := range []struct {
		div  int64
		name string
	}{{100000, "Lakh"}, {1000, "Thousand"}} {
		if n >= u.div {
			parts = append(parts, below100(n/u.div)+" "+u.name)
			n %= u.div
		}
	}
	if n > 0 {
		parts = append(parts, below1000(n))
	}
	return strings.Join(parts, " ")
}

// Words is the amount as an invoice prints it: "Rupees One Lakh Five Thousand
// and Fifty Paise Only".
func (p Paise) Words() string {
	if p < 0 {
		return "Minus " + (-p).Words()
	}
	s := "Rupees " + indian(int64(p)/100)
	if paise := int64(p) % 100; paise > 0 {
		s += " and " + below100(paise) + " Paise"
	}
	return s + " Only"
}
