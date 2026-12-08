package qr

import (
	"bytes"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"testing"
)

// golden.txt holds symbols drawn by segno (testdata/gen.py) for the same data,
// level and mask; every module must agree.
func TestMatchesReferenceEncoder(t *testing.T) {
	raw, err := os.ReadFile("testdata/golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	segnoPadQuirk = true
	defer func() { segnoPadQuirk = false }()
	cases := strings.Split(strings.TrimSpace(string(raw)), "\n\n")
	if len(cases) < 10 {
		t.Fatalf("only %d golden cases", len(cases))
	}
	for _, block := range cases {
		lines := strings.Split(block, "\n")
		head := strings.Fields(lines[0])
		lvl := M
		if head[0] == "L" {
			lvl = L
		}
		ver, _ := strconv.Atoi(head[1])
		mask, _ := strconv.Atoi(head[2])
		data, err := hex.DecodeString(head[4])
		if err != nil {
			t.Fatal(err)
		}
		c, err := encode(data, lvl, mask)
		if err != nil {
			t.Fatalf("%s: %v", lines[0][:12], err)
		}
		if c.Version != ver || c.Size != len(lines)-1 {
			t.Fatalf("%s v%d: got version %d size %d", head[0], ver, c.Version, c.Size)
		}
		for y, row := range lines[1:] {
			for x := range row {
				if c.Dark(x, y) != (row[x] == '1') {
					t.Fatalf("%s v%d mask %d: module (%d,%d) differs", head[0], ver, mask, x, y)
				}
			}
		}
	}
}

func TestEncodePicksSmallestAndFallsBack(t *testing.T) {
	c, err := Encode([]byte("hello"))
	if err != nil || c.Version != 1 || c.Level != M || c.Size != 21 {
		t.Fatalf("got %+v %v", c, err)
	}
	// A signed QR from the IRP is roughly a thousand characters.
	c, err = Encode(bytes.Repeat([]byte("eyJhbGciOiJSUzI1NiJ9."), 50))
	if err != nil || c.Level != M || c.Version < 20 {
		t.Fatalf("got v%d level %d %v", c.Version, c.Level, err)
	}
	// 2400 bytes no longer fits M (2331 at v40) but fits L (2953).
	c, err = Encode(bytes.Repeat([]byte("x"), 2400))
	if err != nil || c.Level != L || c.Version < 30 {
		t.Fatalf("fallback: got v%d level %d %v", c.Version, c.Level, err)
	}
	if _, err := Encode(bytes.Repeat([]byte("x"), 3000)); err != ErrTooLong {
		t.Fatalf("want ErrTooLong, got %v", err)
	}
}

func TestSVG(t *testing.T) {
	c, _ := Encode([]byte("IRN"))
	s := c.SVG()
	if !strings.HasPrefix(s, "<svg") || !strings.Contains(s, `viewBox="0 0 29 29"`) || !strings.Contains(s, "M4 4h1v1h-1z") {
		t.Fatalf("unexpected svg: %.120s", s)
	}
}

// The bit stream for "AB" at 1-M, worked by hand from the standard: mode 0100,
// count 00000010, 'A' 01000001, 'B' 01000010, terminator 0000, then the
// alternating pad codewords up to the 16 data codewords of 1-M.
func TestBitStreamByHand(t *testing.T) {
	var got []byte
	capture = func(cw []byte) { got = append([]byte(nil), cw...) }
	defer func() { capture = nil }()
	if _, err := encode([]byte("AB"), M, 0); err != nil {
		t.Fatal(err)
	}
	want := []byte{0x40, 0x24, 0x14, 0x20, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11}
	if !bytes.Equal(got, want) {
		t.Fatalf("got % x\nwant % x", got, want)
	}
}
