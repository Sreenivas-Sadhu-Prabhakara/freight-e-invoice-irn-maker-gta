// Package qr is a small QR Code encoder (ISO/IEC 18004, model 2), byte mode
// only, at error-correction level L or M. It exists so the tool can print the
// IRP's signed QR string on an invoice without a third-party library and
// without sending the string anywhere to be drawn.
package qr

import (
	"errors"
	"strconv"
	"strings"
)

// Level is the error-correction level.
type Level int

const (
	// M recovers about 15% of damaged codewords; the default for invoices.
	M Level = iota
	// L recovers about 7% and holds more; used when M cannot fit the data.
	L
)

// Code is a finished symbol: Size×Size modules, no quiet zone.
type Code struct {
	Size    int
	Version int
	Level   Level
	Mask    int
	mods    []bool
	isFunc  []bool
	version int
}

// Dark reports whether the module at column x, row y is dark.
func (c *Code) Dark(x, y int) bool { return c.mods[y*c.Size+x] }

// Index 0 is unused so the tables read by version number.
var eccPerBlock = [2][41]int{
	{0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28},
	{0, 7, 10, 15, 20, 26, 18, 20, 24, 30, 18, 20, 24, 26, 30, 22, 24, 28, 30, 28, 28, 28, 28, 30, 30, 26, 28, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30},
}

var numBlocks = [2][41]int{
	{0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49},
	{0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 4, 4, 4, 4, 4, 6, 6, 6, 6, 7, 8, 8, 9, 9, 10, 12, 12, 12, 13, 14, 15, 16, 17, 18, 19, 19, 20, 21, 22, 24, 25},
}

// formatBits is the two-bit level indicator in the format information.
var formatBits = [2]int{0, 1} // M=00, L=01

// segnoPadQuirk reproduces the reference encoder's habit of writing a whole
// zero byte after an already byte-aligned terminator, so the golden test can
// compare every other stage module for module. Both forms decode the same.
var segnoPadQuirk = false

// capture lets a test see the data codewords before error correction.
var capture func([]byte)

// ErrTooLong is returned when the data does not fit in a version 40 symbol.
var ErrTooLong = errors.New("qr: data too long for a QR code at this error-correction level")

// Encode builds the smallest symbol at level M that holds data, falling back
// to level L only if M cannot hold it at version 40.
func Encode(data []byte) (*Code, error) {
	c, err := encode(data, M, -1)
	if errors.Is(err, ErrTooLong) {
		return encode(data, L, -1)
	}
	return c, err
}

func rawDataModules(ver int) int {
	n := (16*ver+128)*ver + 64
	if ver >= 2 {
		align := ver/7 + 2
		n -= (25*align-10)*align - 55
		if ver >= 7 {
			n -= 36
		}
	}
	return n
}

func dataCodewords(ver int, lvl Level) int {
	return rawDataModules(ver)/8 - eccPerBlock[lvl][ver]*numBlocks[lvl][ver]
}

// encode builds a symbol at lvl with the given mask, or the best mask when
// mask is -1.
func encode(data []byte, lvl Level, mask int) (*Code, error) {
	ver := 0
	for v := 1; v <= 40; v++ {
		count := 8
		if v > 9 {
			count = 16
		}
		if 4+count+8*len(data) <= dataCodewords(v, lvl)*8 {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, ErrTooLong
	}

	// Bit stream: byte mode indicator, character count, the bytes.
	var bits []bool
	put := func(val, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, (val>>i)&1 == 1)
		}
	}
	put(0b0100, 4)
	if ver > 9 {
		put(len(data), 16)
	} else {
		put(len(data), 8)
	}
	for _, b := range data {
		put(int(b), 8)
	}
	capBits := dataCodewords(ver, lvl) * 8
	put(0, min(4, capBits-len(bits)))
	put(0, (8-len(bits)%8)%8)
	if segnoPadQuirk && len(bits) < capBits {
		put(0, 8)
	}
	for pad := 0xEC; len(bits) < capBits; pad ^= 0xEC ^ 0x11 {
		put(pad, 8)
	}
	codewords := make([]byte, capBits/8)
	for i, b := range bits {
		if b {
			codewords[i>>3] |= 1 << (7 - uint(i&7))
		}
	}

	if capture != nil {
		capture(codewords)
	}
	size := ver*4 + 17
	c := &Code{Size: size, Version: ver, Level: lvl, mods: make([]bool, size*size), isFunc: make([]bool, size*size), version: ver}
	c.drawFunctionPatterns()
	c.drawCodewords(addECCAndInterleave(codewords, ver, lvl))

	if mask < 0 {
		best := 1 << 30
		for m := 0; m < 8; m++ {
			c.applyMask(m)
			c.drawFormatBits(m)
			if p := c.penalty(); p < best {
				best, mask = p, m
			}
			c.applyMask(m) // XOR undoes it
		}
	}
	c.Mask = mask
	c.applyMask(mask)
	c.drawFormatBits(mask)
	c.isFunc = nil
	return c, nil
}

func (c *Code) set(x, y int, dark bool) {
	c.mods[y*c.Size+x] = dark
	c.isFunc[y*c.Size+x] = true
}

func (c *Code) drawFunctionPatterns() {
	n := c.Size
	for i := 0; i < n; i++ {
		c.set(6, i, i%2 == 0)
		c.set(i, 6, i%2 == 0)
	}
	for _, p := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := p[0]+dx, p[1]+dy
				if x >= 0 && x < n && y >= 0 && y < n {
					d := max(abs(dx), abs(dy))
					c.set(x, y, d != 2 && d != 4)
				}
			}
		}
	}
	pos := alignmentPositions(c.version)
	last := len(pos) - 1
	for i := range pos {
		for j := range pos {
			if (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					c.set(pos[i]+dx, pos[j]+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	c.drawFormatBits(0) // reserves the area; redrawn once the mask is known
	if c.version >= 7 {
		rem := c.version
		for i := 0; i < 12; i++ {
			rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
		}
		v := c.version<<12 | rem
		for i := 0; i < 18; i++ {
			bit := (v>>i)&1 == 1
			a, b := n-11+i%3, i/3
			c.set(a, b, bit)
			c.set(b, a, bit)
		}
	}
}

func alignmentPositions(ver int) []int {
	if ver == 1 {
		return nil
	}
	count := ver/7 + 2
	step := (ver*8 + count*3 + 5) / (count*4 - 4) * 2
	out := make([]int, count)
	out[0] = 6
	for i, p := count-1, ver*4+17-7; i >= 1; i, p = i-1, p-step {
		out[i] = p
	}
	return out
}

func (c *Code) drawFormatBits(mask int) {
	data := formatBits[c.Level]<<3 | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return (bits>>i)&1 == 1 }
	n := c.Size
	for i := 0; i <= 5; i++ {
		c.set(8, i, bit(i))
	}
	c.set(8, 7, bit(6))
	c.set(8, 8, bit(7))
	c.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		c.set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		c.set(n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		c.set(8, n-15+i, bit(i))
	}
	c.set(8, n-8, true)
}

func (c *Code) drawCodewords(data []byte) {
	n := c.Size
	i := 0
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < n; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := vert
				if (right+1)&2 == 0 {
					y = n - 1 - vert
				}
				if !c.isFunc[y*n+x] && i < len(data)*8 {
					c.mods[y*n+x] = (data[i>>3]>>(7-uint(i&7)))&1 == 1
					i++
				}
			}
		}
	}
}

func (c *Code) applyMask(mask int) {
	n := c.Size
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var inv bool
			switch mask {
			case 0:
				inv = (x+y)%2 == 0
			case 1:
				inv = y%2 == 0
			case 2:
				inv = x%3 == 0
			case 3:
				inv = (x+y)%3 == 0
			case 4:
				inv = (x/3+y/2)%2 == 0
			case 5:
				inv = x*y%2+x*y%3 == 0
			case 6:
				inv = (x*y%2+x*y%3)%2 == 0
			case 7:
				inv = ((x+y)%2+x*y%3)%2 == 0
			}
			if inv && !c.isFunc[y*n+x] {
				c.mods[y*n+x] = !c.mods[y*n+x]
			}
		}
	}
}

func addECCAndInterleave(data []byte, ver int, lvl Level) []byte {
	blocks := numBlocks[lvl][ver]
	eccLen := eccPerBlock[lvl][ver]
	raw := rawDataModules(ver) / 8
	short := blocks - raw%blocks
	shortLen := raw / blocks
	div := rsDivisor(eccLen)
	var all [][]byte
	k := 0
	for i := 0; i < blocks; i++ {
		l := shortLen - eccLen
		if i >= short {
			l++
		}
		dat := append([]byte(nil), data[k:k+l]...)
		k += l
		ecc := rsRemainder(dat, div)
		if i < short {
			dat = append(dat, 0)
		}
		all = append(all, append(dat, ecc...))
	}
	var out []byte
	for i := 0; i < len(all[0]); i++ {
		for j := range all {
			if i != shortLen-eccLen || j >= short {
				out = append(out, all[j][i])
			}
		}
	}
	return out
}

func rsDivisor(degree int) []byte {
	res := make([]byte, degree)
	res[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := range res {
			res[j] = gfMul(res[j], root)
			if j+1 < len(res) {
				res[j] ^= res[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	return res
}

func rsRemainder(data, div []byte) []byte {
	res := make([]byte, len(div))
	for _, b := range data {
		f := b ^ res[0]
		copy(res, res[1:])
		res[len(res)-1] = 0
		for i := range res {
			res[i] ^= gfMul(div[i], f)
		}
	}
	return res
}

func gfMul(x, y byte) byte {
	z := 0
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x11D)
		z ^= int((y>>uint(i))&1) * int(x)
	}
	return byte(z)
}

// penalty scores a masked symbol by the four rules of the standard; the
// encoder keeps the mask with the lowest score.
func (c *Code) penalty() int {
	n := c.Size
	res := 0
	line := func(get func(i int) bool) {
		color := false
		run := 0
		var hist [7]int
		for i := 0; i < n; i++ {
			if get(i) == color {
				run++
				if run == 5 {
					res += 3
				} else if run > 5 {
					res++
				}
				continue
			}
			addHistory(run, &hist, n)
			if !color {
				res += countFinder(hist) * 40
			}
			color = get(i)
			run = 1
		}
		if color {
			addHistory(run, &hist, n)
			run = 0
		}
		run += n
		addHistory(run, &hist, n)
		res += countFinder(hist) * 40
	}
	for y := 0; y < n; y++ {
		line(func(x int) bool { return c.Dark(x, y) })
	}
	for x := 0; x < n; x++ {
		line(func(y int) bool { return c.Dark(x, y) })
	}
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			d := c.Dark(x, y)
			if d {
				dark++
			}
			if x < n-1 && y < n-1 && d == c.Dark(x+1, y) && d == c.Dark(x, y+1) && d == c.Dark(x+1, y+1) {
				res += 3
			}
		}
	}
	total := n * n
	res += ((abs(dark*20-total*10)+total-1)/total - 1) * 10
	return res
}

func addHistory(run int, h *[7]int, size int) {
	if h[0] == 0 {
		run += size // light border before the first run
	}
	copy(h[1:], h[:6])
	h[0] = run
}

func countFinder(h [7]int) int {
	n := h[1]
	core := n > 0 && h[2] == n && h[3] == n*3 && h[4] == n && h[5] == n
	out := 0
	if core && h[0] >= n*4 && h[6] >= n {
		out++
	}
	if core && h[6] >= n*4 && h[0] >= n {
		out++
	}
	return out
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// SVG draws the symbol with a four-module quiet zone, one path, scaled by the
// viewBox so it stays sharp at any print size.
func (c *Code) SVG() string {
	var b strings.Builder
	q := c.Size + 8
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `)
	b.WriteString(strconv.Itoa(q) + " " + strconv.Itoa(q))
	b.WriteString(`" shape-rendering="crispEdges"><rect width="100%" height="100%" fill="#fff"/><path fill="#000" d="`)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Dark(x, y) {
				b.WriteString("M" + strconv.Itoa(x+4) + " " + strconv.Itoa(y+4) + "h1v1h-1z")
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}
