// Package pdf writes small, plain PDF 1.4 documents: A4 pages of text in the
// three standard fonts every reader carries, lines and filled rectangles. It
// is just enough to print an invoice with its QR code drawn as vector squares,
// so nothing has to be embedded and nothing leaves the machine.
package pdf

import (
	"bytes"
	"fmt"
	"strings"
)

// A4 in points.
const (
	PageW = 595.28
	PageH = 841.89
)

// Font is one of the standard Type 1 fonts.
type Font int

const (
	Helvetica Font = iota
	HelveticaBold
	Courier
)

var fontNames = []string{"Helvetica", "Helvetica-Bold", "Courier"}

// Doc is a document being built. Coordinates are in points from the top-left
// corner of the page, which is how a layout is easiest to think about; the
// writer flips them to PDF's bottom-left origin.
type Doc struct {
	pages []*bytes.Buffer
	cur   *bytes.Buffer
}

// New starts a document with one empty page.
func New() *Doc {
	d := &Doc{}
	d.AddPage()
	return d
}

// AddPage starts a new page and makes it current.
func (d *Doc) AddPage() {
	d.cur = &bytes.Buffer{}
	d.pages = append(d.pages, d.cur)
}

func num(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

// Text writes s with its baseline at (x, y).
func (d *Doc) Text(x, y, size float64, f Font, s string) {
	fmt.Fprintf(d.cur, "BT /F%d %s Tf %s %s Td (%s) Tj ET\n", f+1, num(size), num(x), num(PageH-y), Escape(s))
}

// TextRight writes s so that it ends at x.
func (d *Doc) TextRight(x, y, size float64, f Font, s string) {
	d.Text(x-Width(f, size, s), y, size, f, s)
}

// Line draws a straight line.
func (d *Doc) Line(x1, y1, x2, y2, width float64) {
	fmt.Fprintf(d.cur, "%s w %s %s m %s %s l S\n", num(width), num(x1), num(PageH-y1), num(x2), num(PageH-y2))
}

// Rect draws a rectangle whose top-left corner is (x, y), filled or outlined.
func (d *Doc) Rect(x, y, w, h float64, fill bool) {
	op := "S"
	if fill {
		op = "f"
	}
	fmt.Fprintf(d.cur, "%s %s %s %s re %s\n", num(x), num(PageH-y-h), num(w), num(h), op)
}

// Gray sets the fill and stroke colour, 0 black to 1 white.
func (d *Doc) Gray(g float64) {
	fmt.Fprintf(d.cur, "%s g %s G\n", num(g), num(g))
}

// Width estimates the printed width of s. Courier is exact (600 units a
// glyph); for Helvetica it uses an average advance, which is what wrapping
// needs and no more.
// shortcut: average Helvetica advance, not the AFM table; switch to per-glyph widths if text ever needs exact right-alignment.
func Width(f Font, size float64, s string) float64 {
	n := float64(len(Escape(s)) - strings.Count(Escape(s), `\`))
	if f == Courier {
		return n * 0.6 * size
	}
	if f == HelveticaBold {
		return n * 0.56 * size
	}
	return n * 0.52 * size
}

// Wrap breaks s into lines no wider than width.
func Wrap(f Font, size, width float64, s string) []string {
	var out []string
	line := ""
	for _, w := range strings.Fields(s) {
		try := w
		if line != "" {
			try = line + " " + w
		}
		if line != "" && Width(f, size, try) > width {
			out = append(out, line)
			line = w
			continue
		}
		line = try
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// Escape makes s safe inside a PDF literal string in the standard fonts'
// encoding: the rupee sign becomes "Rs.", dots and dashes become "-", other characters outside printable
// ASCII become "?", and the three delimiters are backslashed.
func Escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '₹':
			b.WriteString("Rs.")
		case r == '·' || r == '–' || r == '—':
			b.WriteByte('-')
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t' || r == '\n':
			b.WriteByte(' ')
		case r < 32 || r > 126:
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Bytes assembles the finished file.
func (d *Doc) Bytes() []byte {
	var out bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

	// 1 catalog, 2 page tree, 3..5 fonts, then a page and its content per page.
	first := 3 + len(fontNames)
	kids := make([]string, len(d.pages))
	for i := range d.pages {
		kids[i] = fmt.Sprintf("%d 0 R", first+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(d.pages)))
	var fonts []string
	for i, name := range fontNames {
		obj(fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding /WinAnsiEncoding >>", name))
		fonts = append(fonts, fmt.Sprintf("/F%d %d 0 R", i+1, 3+i))
	}
	for i, page := range d.pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /Font << %s >> >> /Contents %d 0 R >>",
			num(PageW), num(PageH), strings.Join(fonts, " "), first+2*i+1))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", page.Len(), page.String()))
	}

	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes()
}
