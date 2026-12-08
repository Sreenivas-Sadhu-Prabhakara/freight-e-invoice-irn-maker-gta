package einv

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// IRPResponse is the part of the IRP's reply to a generate-IRN call the tool
// keeps: the IRN, the acknowledgement and the two signed tokens.
type IRPResponse struct {
	Irn           string `json:"Irn"`
	AckNo         string `json:"AckNo"`
	AckDt         string `json:"AckDt"`
	SignedInvoice string `json:"SignedInvoice"`
	SignedQRCode  string `json:"SignedQRCode"`
}

// QRData is the payload of the signed QR code: the fields the IRP certifies
// about the invoice.
type QRData struct {
	SellerGstin string      `json:"SellerGstin"`
	BuyerGstin  string      `json:"BuyerGstin"`
	DocNo       string      `json:"DocNo"`
	DocTyp      string      `json:"DocTyp"`
	DocDt       string      `json:"DocDt"`
	TotInvVal   json.Number `json:"TotInvVal"`
	ItemCnt     json.Number `json:"ItemCnt"`
	MainHsnCode string      `json:"MainHsnCode"`
	Irn         string      `json:"Irn"`
	IrnDt       string      `json:"IrnDt"`
}

var (
	irnRE   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	ackNoRE = regexp.MustCompile(`^[0-9]{6,20}$`)
)

// AckLayout is how the IRP writes AckDt and IrnDt.
const AckLayout = "2006-01-02 15:04:05"

// ParseResponse reads what the owner pasted from their GSP, ERP or the IRP
// itself. It accepts the bare object, or one wrapped in Data, data, result or
// Result (as an object or as a JSON string), and keys in any letter case.
func ParseResponse(raw string) (IRPResponse, error) {
	obj, err := decodeObject(strings.TrimSpace(raw))
	if err != nil {
		return IRPResponse{}, fmt.Errorf("the IRP response is not JSON: %w", err)
	}
	for depth := 0; depth < 3 && field(obj, "Irn") == ""; depth++ {
		inner := ""
		var innerObj map[string]any
		for k, v := range obj {
			switch strings.ToLower(k) {
			case "data", "result":
				switch t := v.(type) {
				case string:
					inner = t
				case map[string]any:
					innerObj = t
				}
			}
		}
		if innerObj == nil && inner != "" {
			innerObj, _ = decodeObject(inner)
		}
		if innerObj == nil {
			break
		}
		obj = innerObj
	}
	r := IRPResponse{
		Irn: strings.ToLower(field(obj, "Irn")), AckNo: field(obj, "AckNo"), AckDt: field(obj, "AckDt"),
		SignedInvoice: field(obj, "SignedInvoice"), SignedQRCode: field(obj, "SignedQRCode"),
	}
	if r.Irn == "" {
		return r, errors.New("no Irn in the response — paste the full reply the IRP returned for this invoice")
	}
	if !irnRE.MatchString(r.Irn) {
		return r, fmt.Errorf("the Irn %q is not the 64-character hash the IRP issues", r.Irn)
	}
	if !ackNoRE.MatchString(r.AckNo) {
		return r, fmt.Errorf("the AckNo %q is not an acknowledgement number", r.AckNo)
	}
	if _, err := time.ParseInLocation(AckLayout, r.AckDt, IST); err != nil {
		return r, fmt.Errorf("the AckDt %q is not in the IRP's YYYY-MM-DD hh:mm:ss form", r.AckDt)
	}
	if r.SignedQRCode == "" {
		return r, errors.New("no SignedQRCode in the response; it is the string the QR code on the invoice carries")
	}
	return r, nil
}

func decodeObject(s string) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

func field(obj map[string]any, name string) string {
	for k, v := range obj {
		if strings.EqualFold(k, name) {
			switch t := v.(type) {
			case string:
				return strings.TrimSpace(t)
			case json.Number:
				return t.String()
			}
		}
	}
	return ""
}

// DecodeSignedQR reads the payload of the signed QR token without checking
// its signature. The IRP signs a JWT whose payload carries the certified
// fields in a "data" member, as a JSON string or an object.
func DecodeSignedQR(token string) (QRData, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return QRData{}, errors.New("the signed QR is not a signed token (three dot-separated parts)")
	}
	body, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return QRData{}, fmt.Errorf("the signed QR's payload is not base64url: %w", err)
	}
	outer, err := decodeObject(string(body))
	if err != nil {
		return QRData{}, fmt.Errorf("the signed QR's payload is not JSON: %w", err)
	}
	var inner []byte
	switch d := outer["data"].(type) {
	case string:
		inner = []byte(d)
	case map[string]any:
		inner, _ = json.Marshal(d)
	default:
		inner = body
	}
	dec := json.NewDecoder(strings.NewReader(string(inner)))
	dec.UseNumber()
	var q QRData
	if err := dec.Decode(&q); err != nil {
		return QRData{}, fmt.Errorf("the signed QR's data is not the IRP's QR fields: %w", err)
	}
	return q, nil
}

// VerifyRS256 checks the signature of a JWT against the IRP's public key.
func VerifyRS256(token string, key *rsa.PublicKey) error {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return errors.New("not a signed token")
	}
	head, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return errors.New("the token header is not base64url")
	}
	var h struct {
		Alg string `json:"alg"`
	}
	if json.Unmarshal(head, &h) != nil || h.Alg != "RS256" {
		return fmt.Errorf("the token is signed with %q, not RS256", h.Alg)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return errors.New("the token signature is not base64url")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return errors.New("the signature does not match the IRP key — this QR was not signed by that key, or it was altered")
	}
	return nil
}

// CrossCheck compares what the IRP certified in the signed QR with the
// invoice it is being attached to. Any mismatch means the reply belongs to a
// different invoice, or the invoice changed after it was reported.
func CrossCheck(inv Invoice, s Supplier, c Computed, r IRPResponse, q QRData) []Issue {
	inv.Normalise()
	var out []Issue
	bad := func(format string, a ...any) {
		out = append(out, Issue{"error", "irn", fmt.Sprintf(format, a...)})
	}
	eq := func(name, got, want string) {
		if !strings.EqualFold(strings.TrimSpace(got), strings.TrimSpace(want)) {
			bad("%s in the signed QR is %q but the invoice has %q.", name, got, want)
		}
	}
	eq("SellerGstin", q.SellerGstin, NormaliseID(s.GSTIN))
	eq("BuyerGstin", q.BuyerGstin, inv.Buyer.GSTIN)
	eq("DocNo", q.DocNo, inv.No)
	eq("DocTyp", q.DocTyp, inv.DocType)
	eq("DocDt", q.DocDt, IRPDate(inv.Date))
	eq("Irn", q.Irn, r.Irn)
	if v, err := ParsePaise(q.TotInvVal.String()); err != nil || v != c.Total {
		bad("TotInvVal in the signed QR is %s but the invoice total is %s.", q.TotInvVal, c.Total.Rupees())
	}
	if q.ItemCnt.String() != fmt.Sprint(len(inv.Lines)) {
		bad("ItemCnt in the signed QR is %s but the invoice has %d lines.", q.ItemCnt, len(inv.Lines))
	}
	if q.MainHsnCode != "" && q.MainHsnCode != MainSAC(inv) {
		out = append(out, Issue{"warn", "irn", fmt.Sprintf("MainHsnCode in the signed QR is %s; the invoice's largest line is %s.", q.MainHsnCode, MainSAC(inv))})
	}
	return out
}
