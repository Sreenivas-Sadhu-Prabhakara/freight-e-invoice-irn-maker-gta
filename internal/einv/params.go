package einv

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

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
	// charges one of the two forward-charge rates. Check current rules.
	GTARCMRate         Rate `json:"gtaRcmRate"`
	GTAForwardLowRate  Rate `json:"gtaForwardLowRate"`
	GTAForwardHighRate Rate `json:"gtaForwardHighRate"`

	// The small-consignment exemptions for GTA services: freight on one
	// carriage, and freight for all goods to one consignee, at or below these.
	// Check current rules.
	SingleCarriageLimit  Paise `json:"singleCarriageLimit"`
	SingleConsigneeLimit Paise `json:"singleConsigneeLimit"`

	// The IRP lets an IRN be cancelled within this many hours of generation.
	CancelWindowHours int `json:"cancelWindowHours"`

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
		GTAForwardHighRate:   12000,
		SingleCarriageLimit:  1500_00,
		SingleConsigneeLimit: 750_00,
		CancelWindowHours:    24,
	}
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
