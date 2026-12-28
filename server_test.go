package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/freight-e-invoice-irn-maker-gta/internal/einv"
)

const irn = "a5c12dca80e743321740b001fd70953e8738d109865d28ba4013750f2046f229"

type harness struct {
	t    *testing.T
	srv  *httptest.Server
	path string
	now  time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	h := &harness{t: t, path: path, now: time.Date(2026, 12, 5, 12, 0, 0, 0, einv.IST)}
	h.srv = httptest.NewServer(NewServer(store, ui, func() time.Time { return h.now }))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *harness) do(method, path string, body any) (int, []byte, http.Header) {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out, resp.Header
}

func (h *harness) ok(method, path string, body any, into any) []byte {
	h.t.Helper()
	code, out, _ := h.do(method, path, body)
	if code != http.StatusOK {
		h.t.Fatalf("%s %s: %d %s", method, path, code, out)
	}
	if into != nil {
		if err := json.Unmarshal(out, into); err != nil {
			h.t.Fatal(err)
		}
	}
	return out
}

func supplier() einv.Supplier {
	return einv.Supplier{GSTIN: "29ABCDE1234F1ZW", LegalName: "Sharada Roadlines", Addr1: "12 Yeshwanthpur Industrial Area",
		Location: "Bengaluru", PIN: "560022", Category: einv.CatGTA, GTAOption: einv.GTANotOpted, AATO: 8_00_00_000_00,
		PaymentNote: "Bank: SBI A/c 0000 IFSC SBIN0000000"}
}

func freightInvoice() einv.Invoice {
	return einv.Invoice{DocType: "INV", No: "SR/2026-27/0042", Date: "2026-12-05",
		Buyer: einv.Buyer{GSTIN: "33AABCT1234K1ZM", LegalName: "Kaveri Textiles Pvt Ltd", Addr1: "Plot 4, SIPCOT", Location: "Hosur", PIN: "635126"},
		Lines: []einv.Line{{Kind: einv.LineGTA, Description: "Freight (full truck load)", SAC: "996511", CNote: "CN-1042",
			Vehicle: "KA01AB1234", From: "Bengaluru", To: "Hosur", Amount: 45000_00}}}
}

func signedQR(t *testing.T, key *rsa.PrivateKey, total string) string {
	data, _ := json.Marshal(map[string]any{"SellerGstin": "29ABCDE1234F1ZW", "BuyerGstin": "33AABCT1234K1ZM", "DocNo": "SR/2026-27/0042",
		"DocTyp": "INV", "DocDt": "05/12/2026", "TotInvVal": json.Number(total), "ItemCnt": 1, "MainHsnCode": "996511", "Irn": irn, "IrnDt": "2026-12-05 12:10:00"})
	body, _ := json.Marshal(map[string]string{"data": string(data), "iss": "NIC"})
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(body)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return signing + "." + enc.EncodeToString(sig)
}

func TestInvoiceLifecycle(t *testing.T) {
	h := newHarness(t)
	h.ok("PUT", "/api/supplier", supplier(), nil)

	// Preview does not save.
	var view invoiceResponse
	h.ok("POST", "/api/preview", freightInvoice(), &view)
	if view.Computed.RCMTax != 2250_00 || view.Computed.Status != "ready" {
		t.Fatalf("preview: %+v", view.Computed)
	}
	var st stateResponse
	h.ok("GET", "/api/state", nil, &st)
	if len(st.Invoices) != 0 || st.Today != "2026-12-05" || st.Supplier.LegalName != "Sharada Roadlines" {
		t.Fatalf("state: %+v", st)
	}

	h.ok("PUT", "/api/invoice", freightInvoice(), &view)
	id := url.QueryEscape(view.Invoice.ID)
	if code, _, _ := h.do("PUT", "/api/invoice", freightInvoice()); code != http.StatusBadRequest {
		t.Fatalf("duplicate number accepted: %d", code)
	}

	// The IRP file.
	code, raw, hdr := h.do("GET", "/api/irp.json?id="+id, nil)
	if code != 200 || !strings.Contains(hdr.Get("Content-Disposition"), "INV-SR_2026-27_0042.json") {
		t.Fatalf("irp.json: %d %s", code, hdr)
	}
	var payloads []map[string]any
	if err := json.Unmarshal(raw, &payloads); err != nil || len(payloads) != 1 {
		t.Fatalf("payload: %v %s", err, raw)
	}
	if !strings.Contains(string(raw), `"RegRev": "Y"`) || !strings.Contains(string(raw), `"TotInvVal": 47250.00`) {
		t.Fatalf("payload content: %s", raw)
	}

	// The IRP's reply, wrapped the way many GSPs wrap it.
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	inner, _ := json.Marshal(map[string]any{"AckNo": 112610012345678, "AckDt": "2026-12-05 12:10:00", "Irn": irn,
		"SignedInvoice": "a.b.c", "SignedQRCode": signedQR(t, key, "47250.00"), "Status": "ACT"})
	wrapped, _ := json.Marshal(map[string]any{"Status": 1, "Data": string(inner)})

	bad, _ := json.Marshal(map[string]any{"AckNo": "112610012345678", "AckDt": "2026-12-05 12:10:00", "Irn": irn, "SignedQRCode": signedQR(t, key, "1.00")})
	if code, out, _ := h.do("POST", "/api/irn?id="+id, map[string]string{"response": string(bad)}); code != 400 || !strings.Contains(string(out), "TotInvVal") {
		t.Fatalf("mismatched reply accepted: %d %s", code, out)
	}
	h.ok("POST", "/api/irn?id="+id, map[string]string{"response": string(wrapped)}, &view)
	if view.Invoice.IRN == nil || view.Invoice.IRN.Irn != irn || view.Computed.Status != "irn" || view.CancelDeadline != "2026-12-06 12:10:00" {
		t.Fatalf("attached: %+v %q", view.Invoice.IRN, view.CancelDeadline)
	}

	// The PDF carries the IRN and draws the QR.
	code, pdfRaw, hdr := h.do("GET", "/api/invoice.pdf?id="+id, nil)
	if code != 200 || hdr.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(pdfRaw, []byte("%PDF-1.4")) {
		t.Fatalf("pdf: %d %s", code, hdr)
	}
	for _, want := range []string{irn, "112610012345678", "TAX INVOICE", "Reverse charge", "45,000.00", "2,250.00",
		"payable by the recipient under reverse charge", "Rupees Forty Five Thousand Only", " re f"} {
		if !bytes.Contains(pdfRaw, []byte(want)) {
			t.Errorf("pdf lacks %q", want)
		}
	}
	code, svg, _ := h.do("GET", "/api/qr.svg?id="+id, nil)
	if code != 200 || !bytes.HasPrefix(svg, []byte("<svg")) {
		t.Fatalf("qr.svg: %d", code)
	}

	// Locked once reported.
	edit := view.Invoice
	if code, _, _ := h.do("PUT", "/api/invoice", edit); code != 400 {
		t.Fatal("edit after IRN accepted")
	}
	if code, _, _ := h.do("DELETE", "/api/invoice?id="+id, nil); code != 400 {
		t.Fatal("delete after IRN accepted")
	}

	// Cancel inside the window.
	h.now = h.now.Add(23 * time.Hour)
	h.ok("POST", "/api/cancel?id="+id, map[string]any{"reason": 2, "remark": "Wrong consignee"}, &view)
	if view.Computed.Status != "cancelled" {
		t.Fatalf("cancel: %+v", view.Computed.Status)
	}
	_, pdfRaw, _ = h.do("GET", "/api/invoice.pdf?id="+id, nil)
	if !bytes.Contains(pdfRaw, []byte("IRN CANCELLED")) {
		t.Fatal("cancelled PDF not marked")
	}

	// Saved to disk, owner-only.
	info, err := os.Stat(h.path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("data file: %v %v", err, info)
	}
	reopened, err := OpenStore(h.path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(r *einv.Register) {
		if len(r.Invoices) != 1 || r.Invoices[0].Cancelled == nil || r.Invoices[0].IRN.Irn != irn {
			t.Fatalf("reloaded: %+v", r.Invoices)
		}
	})
}

func TestRefusals(t *testing.T) {
	h := newHarness(t)
	if code, _, _ := h.do("PUT", "/api/supplier", map[string]any{"gstin": "29ABCDE1234F1ZX"}); code != 400 {
		t.Fatal("bad GSTIN accepted")
	}
	if code, _, _ := h.do("PUT", "/api/supplier", map[string]any{"unknown": 1}); code != 400 {
		t.Fatal("unknown field accepted")
	}
	p := einv.DefaultParams()
	p.GTARCMRate = 0
	if code, _, _ := h.do("PUT", "/api/params", p); code != 400 {
		t.Fatal("zero rate accepted")
	}
	p = einv.DefaultParams()
	p.EInvoiceThreshold = 10_00_00_000_00
	var st stateResponse
	h.ok("PUT", "/api/params", p, &st)
	if st.Params.EInvoiceThreshold != 10_00_00_000_00 || st.Defaults.EInvoiceThreshold != 5_00_00_000_00 {
		t.Fatalf("params: %+v", st.Params)
	}

	// An invoice with errors saves as a draft but makes no IRP file.
	h.ok("PUT", "/api/supplier", supplier(), nil)
	inv := freightInvoice()
	inv.Buyer.PIN = ""
	var view invoiceResponse
	h.ok("PUT", "/api/invoice", inv, &view)
	if view.Computed.Status != "draft" {
		t.Fatalf("status %q", view.Computed.Status)
	}
	if code, out, _ := h.do("GET", "/api/irp.json?id="+url.QueryEscape(view.Invoice.ID), nil); code != 400 || !strings.Contains(string(out), "errors") {
		t.Fatalf("payload for a draft: %d %s", code, out)
	}
	if code, _, _ := h.do("GET", "/api/qr.svg?id="+url.QueryEscape(view.Invoice.ID), nil); code != 404 {
		t.Fatal("qr without IRN")
	}
	// A draft can still be printed, marked as having no IRN, and deleted.
	if code, raw, _ := h.do("GET", "/api/invoice.pdf?id="+url.QueryEscape(view.Invoice.ID), nil); code != 200 || !bytes.Contains(raw, []byte("No IRN")) {
		t.Fatalf("draft pdf: %d", code)
	}
	h.ok("DELETE", "/api/invoice?id="+url.QueryEscape(view.Invoice.ID), nil, nil)
	if code, _, _ := h.do("GET", "/api/invoice?id="+url.QueryEscape(view.Invoice.ID), nil); code != 404 {
		t.Fatal("deleted invoice still there")
	}
}

func TestServesInterface(t *testing.T) {
	h := newHarness(t)
	code, page, hdr := h.do("GET", "/", nil)
	if code != 200 || !bytes.Contains(page, []byte("<title>")) || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("index: %d", code)
	}
	for _, asset := range []string{"/assets/app.js", "/assets/style.css", "/assets/app.css"} {
		if code, _, _ := h.do("GET", asset, nil); code != 200 {
			t.Errorf("%s: %d", asset, code)
		}
	}
}

func TestMoneyGrouping(t *testing.T) {
	cases := map[einv.Paise]string{0: "0.00", 99: "0.99", 100000: "1,000.00", 12345678901: "12,34,56,789.01", -150000: "-1,500.00"}
	for p, want := range cases {
		if got := money(p); got != want {
			t.Errorf("%d: %q want %q", p, got, want)
		}
	}
}

func TestEmptyDataFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil || !strings.Contains(err.Error(), "backup") {
		t.Fatalf("a cut-off file must not open as a new register: %v", err)
	}
}

// A saved invoice that the tool now rejects (here 12% after it ended, as old data
// files hold) must not print as a clean invoice ready to send.
func TestPDFOfInvoiceWithErrorsIsMarkedDraft(t *testing.T) {
	s := supplier()
	s.GTAOption = einv.GTAFCMHigh
	inv := freightInvoice()
	inv.Buyer.GSTIN = "29AAACG4321M1ZJ"
	asOf := time.Date(2026, 12, 28, 12, 0, 0, 0, einv.IST)
	print := func(tax einv.GTATax) []byte {
		inv.GTATax = &tax
		raw, err := InvoicePDF(inv, s, einv.Compute(inv, s, einv.DefaultParams(), asOf))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if raw := print(einv.GTATax{Option: einv.GTAFCMHigh, RCMRate: 5000, ForwardRate: 12000}); !bytes.Contains(raw, []byte("DRAFT - not to be issued")) {
		t.Fatal("a 12% invoice dated after 21 September 2025 printed without a draft mark")
	}
	if raw := print(einv.GTATax{Option: einv.GTAFCMHigh, RCMRate: 5000, ForwardRate: 18000}); bytes.Contains(raw, []byte("DRAFT")) {
		t.Fatal("a correct invoice printed as a draft")
	}
}
