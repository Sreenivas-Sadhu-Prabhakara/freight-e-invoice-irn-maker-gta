package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/freight-e-invoice-irn-maker-gta/internal/einv"
	"github.com/sreenivas-sadhu-prabhakara/freight-e-invoice-irn-maker-gta/internal/qr"
)

// maxBodyBytes caps every request body. An IRP reply with its signed invoice
// is a few tens of kilobytes; nothing the interface sends comes near this.
const maxBodyBytes = 2 << 20

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin and loopback; there is no outbound request.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
}

// NewServer builds the router. now is the clock, injectable for tests.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("PUT /api/supplier", s.handlePutSupplier)
	s.mux.HandleFunc("PUT /api/params", s.handlePutParams)
	s.mux.HandleFunc("POST /api/preview", s.handlePreview)
	s.mux.HandleFunc("GET /api/invoice", s.handleGetInvoice)
	s.mux.HandleFunc("PUT /api/invoice", s.handlePutInvoice)
	s.mux.HandleFunc("DELETE /api/invoice", s.handleDeleteInvoice)
	s.mux.HandleFunc("GET /api/irp.json", s.handlePayload)
	s.mux.HandleFunc("POST /api/irn", s.handleAttach)
	s.mux.HandleFunc("POST /api/cancel", s.handleCancel)
	s.mux.HandleFunc("GET /api/invoice.pdf", s.handlePDF)
	s.mux.HandleFunc("GET /api/qr.svg", s.handleQR)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) today() time.Time { return s.now().In(einv.IST) }

type stateResponse struct {
	Today         string            `json:"today"`
	DataFile      string            `json:"dataFile"`
	Supplier      einv.Supplier     `json:"supplier"`
	Params        einv.Params       `json:"params"`
	Defaults      einv.Params       `json:"defaults"`
	Invoices      []einv.Summary    `json:"invoices"`
	States        map[int]string    `json:"states"`
	ExemptReasons map[string]string `json:"exemptReasons"`
	CancelReasons map[int]string    `json:"cancelReasons"`
	// Outdated are saved figures that are no longer the law; the dates tell the
	// form which exemptions to offer and when to ask about e-commerce goods.
	Outdated        []einv.OutdatedFigure `json:"outdated"`
	ParamHints      map[string]string     `json:"paramHints"`
	SmallLoadsEnded string                `json:"smallLoadsEnded"`
	EcoGoodsFrom    string                `json:"ecoGoodsFrom"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today: s.today().Format("2006-01-02"), DataFile: s.store.Path(), Defaults: einv.DefaultParams(),
		States: einv.States, ExemptReasons: einv.ExemptReasons, CancelReasons: einv.CancelReasons,
		ParamHints: einv.ParamHints(), SmallLoadsEnded: einv.SmallLoadsEnded, EcoGoodsFrom: einv.EcoGoodsTaxedFrom,
	}
	s.store.Read(func(reg *einv.Register) {
		out.Supplier, out.Params, out.Invoices = reg.Supplier, reg.Params, reg.List(s.today())
		out.Outdated = reg.Params.Outdated()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutSupplier(w http.ResponseWriter, r *http.Request) {
	var in einv.Supplier
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *einv.Register) error { return reg.SetSupplier(in) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutParams(w http.ResponseWriter, r *http.Request) {
	var in einv.Params
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := in.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *einv.Register) error { reg.Params = in; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

type invoiceResponse struct {
	Invoice        einv.Invoice  `json:"invoice"`
	Computed       einv.Computed `json:"computed"`
	CancelDeadline string        `json:"cancelDeadline,omitempty"`
}

func (s *Server) view(reg *einv.Register, inv einv.Invoice) invoiceResponse {
	out := invoiceResponse{Invoice: inv, Computed: reg.Compute(inv, s.today())}
	if d, ok := reg.CancelDeadline(inv); ok {
		out.CancelDeadline = d.Format(einv.AckLayout)
	}
	return out
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var in einv.Invoice
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.Normalise()
	in.GTATax = nil // a preview shows what saving would give
	var out invoiceResponse
	s.store.Read(func(reg *einv.Register) { out = s.view(reg, in) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetInvoice(w http.ResponseWriter, r *http.Request) {
	var out invoiceResponse
	found := false
	s.store.Read(func(reg *einv.Register) {
		var inv einv.Invoice
		if inv, found = reg.Get(r.URL.Query().Get("id")); found {
			out = s.view(reg, inv)
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, errors.New("no such invoice"))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutInvoice(w http.ResponseWriter, r *http.Request) {
	var in einv.Invoice
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out invoiceResponse
	if err := s.store.Write(func(reg *einv.Register) error {
		saved, err := reg.Put(in)
		if err == nil {
			out = s.view(reg, saved)
		}
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteInvoice(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(reg *einv.Register) error { return reg.Remove(id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handlePayload(w http.ResponseWriter, r *http.Request) {
	var payload einv.Payload
	var err error
	s.store.Read(func(reg *einv.Register) { payload, err = reg.Payload(r.URL.Query().Get("id"), s.today()) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// The IRP's bulk upload takes an array of invoices; one file per invoice
	// keeps the reply easy to match back.
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.json"`, fileName(payload.DocDtls.Typ+"-"+payload.DocDtls.No)))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode([]einv.Payload{payload})
}

func (s *Server) handleAttach(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Response string `json:"response"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out invoiceResponse
	var issues []einv.Issue
	if err := s.store.Write(func(reg *einv.Register) error {
		inv, found, err := reg.AttachIRN(r.URL.Query().Get("id"), in.Response, s.now())
		issues = found
		if err == nil {
			out = s.view(reg, inv)
		}
		return err
	}); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "issues": issues})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason int    `json:"reason"`
		Remark string `json:"remark"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out invoiceResponse
	if err := s.store.Write(func(reg *einv.Register) error {
		inv, err := reg.Cancel(r.URL.Query().Get("id"), in.Reason, in.Remark, s.now())
		if err == nil {
			out = s.view(reg, inv)
		}
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	var body []byte
	var name string
	var err error
	s.store.Read(func(reg *einv.Register) {
		inv, ok := reg.Get(r.URL.Query().Get("id"))
		if !ok {
			err = errors.New("no such invoice")
			return
		}
		name = fileName(inv.DocType + "-" + inv.No)
		body, err = InvoicePDF(inv, reg.Supplier, reg.Compute(inv, s.today()))
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, name))
	_, _ = w.Write(body)
}

func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	var token string
	s.store.Read(func(reg *einv.Register) {
		if inv, ok := reg.Get(r.URL.Query().Get("id")); ok && inv.IRN != nil {
			token = inv.IRN.SignedQRCode
		}
	})
	if token == "" {
		writeError(w, http.StatusNotFound, errors.New("this invoice has no signed QR"))
		return
	}
	code, err := qr.Encode([]byte(token))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	_, _ = io.WriteString(w, code.SVG())
}

// fileName keeps a document number usable as a file name.
func fileName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '_'
	}, s)
}

func decodeBody(r *http.Request, target any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
