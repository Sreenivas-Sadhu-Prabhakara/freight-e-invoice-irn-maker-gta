package einv

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Rules that changed on a fixed date. Each date and past figure lives here only.
const (
	// GTA forward charge with input tax credit: 18% for supplies from 22 September
	// 2025, 12% before. GST Council FAQ, September 2025, Q60:
	// https://gstcouncil.gov.in/sites/default/files/2025-09/faq.pdf
	GTAHighRateFrom        = "2025-09-22"
	gtaHighRateNow    Rate = 18000
	gtaHighRateBefore Rate = 12000

	// The two small-consignment exemptions ended on 18 July 2022. Notification
	// 04/2022–Central Tax (Rate), para (A)(f), omitted serial 21 (b) and (c):
	// https://gstcouncil.gov.in/sites/default/files/2024-05/04_2022-ctr-eng_1.pdf
	SmallLoadsEnded = "2022-07-18"

	// From 1 November 2026 entry 21A (GTA service to unregistered persons) does
	// not cover goods supplied through an e-commerce operator. Notification
	// 07/2026–Central Tax (Rate), para (a)(iii):
	// https://www.caalley.com/gst26/cgst-rate-notification-07.pdf
	EcoGoodsTaxedFrom = "2026-11-01"

	// FORM GST INV-01 is schema version 1.2 from 1 January 2027. Notification
	// 05/2026–Central Tax, para 67:
	// https://taxguru.in/wp-content/uploads/2026/10/central-tax-notification-no-05-2026-gst-rules-amended-for-2026-27.pdf
	schema12From = "2027-01-01"
)

// onOrAfter reports whether d falls on or after a rule's date. An unreadable
// (zero) date is judged by the rule in force now.
func onOrAfter(d time.Time, rule string) bool {
	return d.IsZero() || !d.Before(mustDay(rule))
}

func longDay(rule string) string { return mustDay(rule).Format("2 January 2006") }

func dayBefore(rule string) string {
	return mustDay(rule).AddDate(0, 0, -1).Format("2 January 2006")
}

// Params are every figure the tool relies on that a notification sets and a
// later notification can change. Each is a default the owner can override in
// the interface; none of them is hidden in the code below.
type Params struct {
	// E-invoicing is mandatory for B2B supplies once aggregate turnover in
	// any financial year from 2017-18 exceeds this. ₹5 crore from 1 August
	// 2023 (Notification 10/2023–Central Tax). Check current rules.
	EInvoiceThreshold Paise `json:"eInvoiceThreshold"`

	// Taxpayers at or above ReportingWindowAATO must report an invoice to
	// the IRP within ReportingWindowDays of its date, or the IRP refuses it.
	// Introduced at ₹100 crore in 2023 and since widened; check current rules.
	ReportingWindowDays int   `json:"reportingWindowDays"`
	ReportingWindowAATO Paise `json:"reportingWindowAato"`

	// GST on goods transport agency services. Under reverse charge the
	// recipient pays GTARCMRate; a GTA that has opted to pay tax itself
	// charges one of the two forward-charge rates. GTAForwardHighRate is for
	// supplies from GTAHighRateFrom. Check current rules.
	GTARCMRate         Rate `json:"gtaRcmRate"`
	GTAForwardLowRate  Rate `json:"gtaForwardLowRate"`
	GTAForwardHighRate Rate `json:"gtaForwardHighRate"`

	// The small-consignment exemptions for GTA services: freight on one
	// carriage, and freight for all goods to one consignee, at or below these.
	// They apply only to supplies before SmallLoadsEnded.
	SingleCarriageLimit  Paise `json:"singleCarriageLimit"`
	SingleConsigneeLimit Paise `json:"singleConsigneeLimit"`

	// The IRP lets an IRN be cancelled within this many hours of generation.
	CancelWindowHours int `json:"cancelWindowHours"`

	// Documents dated from this day go to the IRP as schema version 1.2, earlier
	// ones as 1.1. A setting, because no portal notice says how long 1.1 is taken.
	IRPSchema12From string `json:"irpSchema12From"`

	// The IRP's public key or certificate in PEM form. When present, the
	// signature on every signed QR attached is verified against it.
	IRPPublicKeyPEM string `json:"irpPublicKeyPem"`
}

// DefaultParams are the figures the tool ships with.
func DefaultParams() Params {
	return Params{
		EInvoiceThreshold:    5_00_00_000_00, // ₹5 crore in paise
		ReportingWindowDays:  30,
		ReportingWindowAATO:  10_00_00_000_00, // ₹10 crore
		GTARCMRate:           5000,
		GTAForwardLowRate:    5000,
		GTAForwardHighRate:   gtaHighRateNow,
		SingleCarriageLimit:  1500_00,
		SingleConsigneeLimit: 750_00,
		CancelWindowHours:    24,
		IRPSchema12From:      schema12From,
	}
}

// ParamHints say beside a figure in Settings which dates it is for.
func ParamHints() map[string]string {
	old := "only up to " + dayBefore(SmallLoadsEnded) + ", ended since"
	return map[string]string{
		"gtaForwardHighRate":   fmt.Sprintf("%% from %s; %s%% is used before that", longDay(GTAHighRateFrom), gtaHighRateBefore),
		"singleCarriageLimit":  old,
		"singleConsigneeLimit": old,
		"irpSchema12From":      "1.1 is used before this date",
	}
}

// OutdatedFigure is a saved figure that a notification has since replaced.
type OutdatedFigure struct {
	Param   string `json:"param"`
	Current Rate   `json:"current"`
	Msg     string `json:"msg"`
}

// Outdated names the saved figures that are no longer the law. They are never
// changed without the owner asking for it.
func (p Params) Outdated() []OutdatedFigure {
	out := []OutdatedFigure{}
	if p.GTAForwardHighRate == gtaHighRateBefore {
		out = append(out, OutdatedFigure{"gtaForwardHighRate", gtaHighRateNow, fmt.Sprintf(
			"Your saved figure for GTA forward charge with input tax credit is %s%%. It is out of date since %s: the rate is now %s%%. Supplies before that date stay at %s%%.",
			gtaHighRateBefore, longDay(GTAHighRateFrom), gtaHighRateNow, gtaHighRateBefore)})
	}
	return out
}

// gtaHighRateOn is the forward-charge rate with input tax credit on a day.
func (p Params) gtaHighRateOn(day time.Time) Rate {
	if onOrAfter(day, GTAHighRateFrom) {
		return p.GTAForwardHighRate
	}
	return gtaHighRateBefore
}

// SchemaVersion is the e-invoice schema version for a document date.
func (p Params) SchemaVersion(day time.Time) string {
	if onOrAfter(day, p.IRPSchema12From) {
		return "1.2"
	}
	return "1.1"
}

// Validate refuses figures that cannot be meant.
func (p Params) Validate() error {
	switch {
	case p.EInvoiceThreshold < 0, p.ReportingWindowAATO < 0, p.SingleCarriageLimit < 0, p.SingleConsigneeLimit < 0:
		return errors.New("thresholds cannot be negative")
	case p.ReportingWindowDays < 0 || p.ReportingWindowDays > 3650:
		return fmt.Errorf("a reporting window of %d days is not plausible", p.ReportingWindowDays)
	case p.CancelWindowHours < 0 || p.CancelWindowHours > 24*365:
		return fmt.Errorf("a cancellation window of %d hours is not plausible", p.CancelWindowHours)
	}
	if _, err := ParseDay(p.IRPSchema12From); err != nil {
		return fmt.Errorf("start of schema version 1.2: %w", err)
	}
	for _, r := range []Rate{p.GTARCMRate, p.GTAForwardLowRate, p.GTAForwardHighRate} {
		if r <= 0 || r > 28000 {
			return fmt.Errorf("a GTA rate of %s%% is not plausible", r)
		}
	}
	if strings.TrimSpace(p.IRPPublicKeyPEM) != "" {
		if _, err := ParsePublicKey(p.IRPPublicKeyPEM); err != nil {
			return err
		}
	}
	return nil
}

// ParsePublicKey reads an RSA public key from a PEM block: a PUBLIC KEY, an
// RSA PUBLIC KEY or a CERTIFICATE.
func ParsePublicKey(raw string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(raw)))
	if block == nil {
		return nil, errors.New("the IRP key is not in PEM form (it should start with -----BEGIN)")
	}
	var key any
	var err error
	switch block.Type {
	case "PUBLIC KEY":
		key, err = x509.ParsePKIXPublicKey(block.Bytes)
	case "RSA PUBLIC KEY":
		key, err = x509.ParsePKCS1PublicKey(block.Bytes)
	case "CERTIFICATE":
		var cert *x509.Certificate
		cert, err = x509.ParseCertificate(block.Bytes)
		if err == nil {
			key = cert.PublicKey
		}
	default:
		return nil, fmt.Errorf("a PEM %q block is not a public key or certificate", block.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the IRP key: %w", err)
	}
	rsaKey, ok := key.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("the IRP key is not an RSA key; the IRP signs with RS256")
	}
	return rsaKey, nil
}
