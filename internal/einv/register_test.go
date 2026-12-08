package einv

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"
	"time"
)

const testIRN = "a5c12dca80e743321740b001fd70953e8738d109865d28ba4013750f2046f229"

var testKey, _ = rsa.GenerateKey(rand.Reader, 2048)

func pemOf(k *rsa.PrivateKey) string {
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

// signQR builds a token shaped like the IRP's signed QR: an RS256 JWT whose
// payload holds the certified fields as a JSON string in "data".
func signQR(t *testing.T, k *rsa.PrivateKey, q QRData) string {
	t.Helper()
	data, _ := json.Marshal(q)
	body, _ := json.Marshal(map[string]string{"data": string(data), "iss": "NIC"})
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(body)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return signing + "." + enc.EncodeToString(sig)
}

func qrFor(inv Invoice, total string) QRData {
	return QRData{SellerGstin: ownGSTIN, BuyerGstin: inv.Buyer.GSTIN, DocNo: inv.No, DocTyp: "INV", DocDt: IRPDate(inv.Date),
		TotInvVal: json.Number(total), ItemCnt: json.Number(fmt.Sprint(len(inv.Lines))), MainHsnCode: "996511", Irn: testIRN, IrnDt: "2026-12-05 11:20:00"}
}

func response(qr string, ackDt string) string {
	return fmt.Sprintf(`{"AckNo":112610012345678,"AckDt":%q,"Irn":%q,"SignedInvoice":"x.y.z","SignedQRCode":%q,"Status":"ACT"}`, ackDt, testIRN, qr)
}

func newRegister() (*Register, Invoice) {
	r := New()
	if err := r.SetSupplier(gta(GTANotOpted)); err != nil {
		panic(err)
	}
	inv, err := r.Put(invoice(buyer(tnBuyer), freight(45000_00)))
	if err != nil {
		panic(err)
	}
	return r, inv
}

func TestPutRefusesDuplicatesPerFinancialYear(t *testing.T) {
	r, inv := newRegister()
	if inv.ID != "2026-27/INV/SR/2026-27/0042" {
		t.Fatalf("id %q", inv.ID)
	}
	if _, err := r.Put(invoice(buyer(kaBuyer), freight(1))); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate: %v", err)
	}
	next := invoice(buyer(kaBuyer), freight(1))
	next.Date = "2027-04-02" // same number, next financial year
	if _, err := r.Put(next); err != nil {
		t.Fatalf("a new financial year may reuse a number: %v", err)
	}
	// Editing keeps the record and may renumber it.
	inv.No = "SR/2026-27/0043"
	edited, err := r.Put(inv)
	if err != nil || edited.ID != "2026-27/INV/SR/2026-27/0043" || len(r.Invoices) != 2 {
		t.Fatalf("edit: %v %q %d", err, edited.ID, len(r.Invoices))
	}
	if _, err := r.Put(Invoice{ID: "nope", No: "X1", Date: "2026-12-01"}); err == nil {
		t.Fatal("editing a missing invoice must fail")
	}
}

func TestAttachIRNChecksTheSignedQR(t *testing.T) {
	r, inv := newRegister()
	now := mustDay("2026-12-05").Add(12 * time.Hour)

	// A reply for a different total is refused.
	wrong := signQR(t, testKey, qrFor(inv, "45000.00"))
	if _, _, err := r.AttachIRN(inv.ID, response(wrong, "2026-12-05 11:20:00"), now); err == nil || !strings.Contains(err.Error(), "TotInvVal") {
		t.Fatalf("total mismatch: %v", err)
	}

	right := signQR(t, testKey, qrFor(inv, "47250"))
	got, issues, err := r.AttachIRN(inv.ID, response(right, "2026-12-05 11:20:00"), now)
	if err != nil || len(issues) != 0 {
		t.Fatalf("attach: %v %v", err, issues)
	}
	if got.IRN.Irn != testIRN || got.IRN.AckNo != "112610012345678" || !strings.HasPrefix(got.IRN.Signature, "not verified") {
		t.Fatalf("record: %+v", got.IRN)
	}

	// Locked: no edit, no delete, no second attach, no payload.
	if _, err := r.Put(got); err == nil {
		t.Fatal("an invoice with an IRN must not be editable")
	}
	if err := r.Remove(got.ID); err == nil {
		t.Fatal("an invoice with an IRN must not be deletable")
	}
	if _, _, err := r.AttachIRN(got.ID, response(right, "2026-12-05 11:20:00"), now); err == nil {
		t.Fatal("second attach")
	}
	if _, err := r.Payload(got.ID, now); err == nil {
		t.Fatal("no payload once an IRN exists")
	}
	if err := r.SetSupplier(gta(GTAFCMHigh)); err != nil {
		t.Fatalf("changing the GTA option is allowed: %v", err)
	}
	s := gta(GTANotOpted)
	s.GSTIN = "27AAPFU0939F1ZV"
	if err := r.SetSupplier(s); err == nil {
		t.Fatal("the GSTIN cannot change under issued IRNs")
	}
}

func TestAttachIRNVerifiesSignatureWhenKeyOnFile(t *testing.T) {
	r, inv := newRegister()
	r.Params.IRPPublicKeyPEM = pemOf(testKey)
	if err := r.Params.Validate(); err != nil {
		t.Fatal(err)
	}
	now := mustDay("2026-12-05").Add(12 * time.Hour)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	forged := signQR(t, other, qrFor(inv, "47250.00"))
	if _, _, err := r.AttachIRN(inv.ID, response(forged, "2026-12-05 11:20:00"), now); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("forged: %v", err)
	}
	good := signQR(t, testKey, qrFor(inv, "47250.00"))
	got, _, err := r.AttachIRN(inv.ID, response(good, "2026-12-05 11:20:00"), now)
	if err != nil || !strings.HasPrefix(got.IRN.Signature, "verified") {
		t.Fatalf("good: %v %+v", err, got.IRN)
	}
}

func TestCancelWindowAndNumberReuse(t *testing.T) {
	r, inv := newRegister()
	ack := "2026-12-05 11:20:00"
	if _, err := r.Cancel(inv.ID, 2, "typo", time.Now()); err == nil {
		t.Fatal("nothing to cancel before an IRN")
	}
	if _, _, err := r.AttachIRN(inv.ID, response(signQR(t, testKey, qrFor(inv, "47250.00")), ack), mustDay("2026-12-05")); err != nil {
		t.Fatal(err)
	}
	ackAt, _ := time.ParseInLocation(AckLayout, ack, IST)
	if _, err := r.Cancel(inv.ID, 9, "typo", ackAt); err == nil {
		t.Fatal("unknown reason")
	}
	if _, err := r.Cancel(inv.ID, 2, " ", ackAt); err == nil {
		t.Fatal("remark required")
	}
	if _, err := r.Cancel(inv.ID, 2, "Wrong consignee", ackAt.Add(24*time.Hour+time.Second)); err == nil || !strings.Contains(err.Error(), "credit note") {
		t.Fatalf("past the window: %v", err)
	}
	got, err := r.Cancel(inv.ID, 2, "Wrong consignee", ackAt.Add(24*time.Hour))
	if err != nil || got.Cancelled == nil || got.Cancelled.Reason != 2 {
		t.Fatalf("cancel: %v", err)
	}
	if c := r.Compute(got, ackAt); c.Status != "cancelled" {
		t.Fatalf("status %q", c.Status)
	}
	if _, err := r.Cancel(inv.ID, 2, "again", ackAt); err == nil {
		t.Fatal("double cancel")
	}
	// The number is spent even after cancellation.
	if _, err := r.Put(invoice(buyer(tnBuyer), freight(1))); err == nil || !strings.Contains(err.Error(), "even after cancellation") {
		t.Fatalf("reuse: %v", err)
	}
}

func TestParseResponseShapes(t *testing.T) {
	qr := "a.b.c"
	inner := fmt.Sprintf(`{"ackno":"112610012345678","ackdt":"2026-12-05 11:20:00","irn":"%s","signedqrcode":"%s"}`, strings.ToUpper(testIRN), qr)
	wrapped, _ := json.Marshal(map[string]any{"Status": 1, "Data": inner})
	for name, raw := range map[string]string{
		"bare":          inner,
		"data string":   string(wrapped),
		"result object": `{"success":true,"result":` + inner + `}`,
	} {
		r, err := ParseResponse(raw)
		if err != nil || r.Irn != testIRN || r.SignedQRCode != qr || r.AckNo != "112610012345678" {
			t.Errorf("%s: %+v %v", name, r, err)
		}
	}
	for name, raw := range map[string]string{
		"not json": "IRN: abc",
		"no irn":   `{"Status":0,"ErrorDetails":[{"ErrorCode":"2150","ErrorMessage":"Duplicate IRN"}]}`,
		"short":    `{"Irn":"abc","AckNo":"1","AckDt":"x","SignedQRCode":"a.b.c"}`,
		"no qr":    fmt.Sprintf(`{"Irn":"%s","AckNo":"112610012345678","AckDt":"2026-12-05 11:20:00"}`, testIRN),
		"bad date": fmt.Sprintf(`{"Irn":"%s","AckNo":"112610012345678","AckDt":"05/12/2026","SignedQRCode":"a.b.c"}`, testIRN),
	} {
		if _, err := ParseResponse(raw); err == nil {
			t.Errorf("%s: should be refused", name)
		}
	}
}

func TestDecodeSignedQRObjectData(t *testing.T) {
	enc := base64.RawURLEncoding
	body := `{"data":{"SellerGstin":"29ABCDE1234F1ZW","DocNo":"A1","TotInvVal":10.5,"ItemCnt":1},"iss":"NIC"}`
	q, err := DecodeSignedQR(enc.EncodeToString([]byte(`{"alg":"RS256"}`)) + "." + enc.EncodeToString([]byte(body)) + ".sig")
	if err != nil || q.DocNo != "A1" || q.TotInvVal.String() != "10.5" {
		t.Fatalf("%+v %v", q, err)
	}
	if _, err := DecodeSignedQR("not-a-token"); err == nil {
		t.Fatal("must refuse")
	}
}

func TestParamsValidate(t *testing.T) {
	p := DefaultParams()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.GTARCMRate = 0
	if p.Validate() == nil {
		t.Fatal("zero rate")
	}
	p = DefaultParams()
	p.IRPPublicKeyPEM = "hello"
	if p.Validate() == nil {
		t.Fatal("bad PEM")
	}
}

func TestListNewestFirst(t *testing.T) {
	r, _ := newRegister()
	older := invoice(buyer(kaBuyer), freight(500_00))
	older.No, older.Date = "SR/2026-27/0001", "2026-11-01"
	if _, err := r.Put(older); err != nil {
		t.Fatal(err)
	}
	l := r.List(asOf())
	if len(l) != 2 || l[0].No != "SR/2026-27/0042" || l[1].Status != "ready" || !l[0].ReverseCharge {
		t.Fatalf("%+v", l)
	}
}
