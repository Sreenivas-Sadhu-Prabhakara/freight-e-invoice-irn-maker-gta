package pdf

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"testing"
)

func TestStructureAndXref(t *testing.T) {
	d := New()
	d.Text(40, 60, 12, HelveticaBold, "Tax invoice (copy) ₹ 1,000")
	d.Rect(10, 10, 5, 5, true)
	d.AddPage()
	d.Line(0, 0, 100, 100, 0.5)
	raw := d.Bytes()

	if !bytes.HasPrefix(raw, []byte("%PDF-1.4")) || !bytes.HasSuffix(raw, []byte("%%EOF\n")) {
		t.Fatal("missing header or trailer")
	}
	m := regexp.MustCompile(`startxref\n(\d+)\n`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("no startxref")
	}
	at, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(raw[at:], []byte("xref\n0 10\n")) { // 2 + 3 fonts + 2 pages × 2, plus entry 0
		t.Fatalf("startxref does not point at the xref table: %q", raw[at:at+12])
	}
	entries := regexp.MustCompile(`(\d{10}) 00000 n`).FindAllSubmatch(raw[at:], -1)
	if len(entries) != 9 {
		t.Fatalf("got %d xref entries", len(entries))
	}
	for i, e := range entries {
		off, _ := strconv.Atoi(string(e[1]))
		if want := fmt.Sprintf("%d 0 obj", i+1); !bytes.HasPrefix(raw[off:], []byte(want)) {
			t.Fatalf("xref entry %d points at %q", i+1, raw[off:off+8])
		}
	}
	if !bytes.Contains(raw, []byte(`(Tax invoice \(copy\) Rs. 1,000) Tj`)) {
		t.Fatal("text not escaped as expected")
	}
	if !bytes.Contains(raw, []byte("/Count 2")) {
		t.Fatal("page count wrong")
	}
}

func TestWrapAndWidth(t *testing.T) {
	if w := Width(Courier, 10, "12345.00"); w != 48 {
		t.Fatalf("courier width %v", w)
	}
	lines := Wrap(Helvetica, 10, 60, "Freight charges for consignment note CN-1042 Bengaluru to Chennai")
	if len(lines) < 3 {
		t.Fatalf("expected wrapping, got %q", lines)
	}
	for _, l := range lines {
		if Width(Helvetica, 10, l) > 60 && len(regexp.MustCompile(`\s`).FindAllString(l, -1)) > 0 {
			t.Fatalf("line too wide: %q", l)
		}
	}
	if Escape("a\\bé") != `a\\b?` {
		t.Fatalf("escape: %q", Escape("a\\bé"))
	}
}

func TestEscapeDotsAndDashes(t *testing.T) {
	if got := Escape("a · b–c"); got != "a - b-c" {
		t.Fatalf("got %q", got)
	}
}
