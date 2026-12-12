package idgfx

// The decoder in here is the browser module's parse() (src/js/idmods/gfx.js)
// written out in Go: the payload contract has two readers, so it is checked on
// both sides. Test only - nothing in the build reads the payload back.

import (
	"strconv"
	"strings"
	"testing"
)

// markers are the bytes that start an element; no path data byte is one.
const markers = "~@{!OR"

// decoded is one glyph as the module sees it: the paint it applies at the root
// and the shapes with the paint that deviates from it.
type decoded struct {
	ViewBox string
	Paint   Paint
	Shapes  []Shape
}

func decode(t *testing.T, payload string) map[string]*decoded {
	t.Helper()
	out := make(map[string]*decoded, 80)
	for _, line := range strings.Split(strings.TrimSuffix(payload, "\n"), "\n") {
		if line == "" {
			continue
		}
		bar := strings.IndexByte(line, '|')
		if bar < 1 {
			t.Fatalf("line %q has no name", line)
		}
		out[line[:bar]] = decodeOne(t, line[bar+1:])
	}
	return out
}

func decodeOne(t *testing.T, body string) *decoded {
	t.Helper()
	g := &decoded{ViewBox: Preset.ViewBox}
	var next Paint
	glyphDone := false
	add := func(d string) {
		segs, err := parsePath(d)
		if err != nil {
			t.Fatalf("decoded %q: %v", d, err)
		}
		g.Shapes = append(g.Shapes, Shape{D: d, segs: segs, bounds: bounds(segs), Paint: next})
		next = Paint{}
	}
	for i := 0; i < len(body); {
		c := body[i]
		j := nextMarker(body, i+1)
		switch {
		case c == '~':
			box := strings.Fields(body[i+1 : j])
			if len(box) == 2 {
				box = append([]string{"0", "0"}, box...)
			}
			g.ViewBox = strings.Join(box, " ")
		case c == '{':
			k := strings.IndexByte(body[i:], '}') + i
			p := decodeAttrs(t, body[i+1:k])
			if glyphDone {
				next = p
			} else {
				g.Paint, glyphDone = p, true
			}
			j = k + 1
		case c == '!':
			p := Paint{Fill: "currentColor", Stroke: "none"}
			if colon := strings.IndexByte(body[i+1:], ':'); colon > -1 && i+1+colon < j {
				p.Fill = body[i+1 : i+1+colon]
				j = i + 1 + colon + 1
			} else {
				j = i + 1
			}
			if glyphDone {
				next = p
			} else {
				g.Paint, glyphDone = p, true
			}
		case c == 'O' || c == 'R':
			count := 3
			if c == 'R' {
				count = 5
			}
			args, end := macroArgs(t, body, i+1, count)
			add(expand(string(c), args))
			j = end
		default:
			add(strings.TrimSpace(body[i:j]))
		}
		i = j
	}
	return g
}

// macroArgs reads the numbers of an O/R token. The token has no terminator of
// its own - the count is the terminator - so it is read number by number.
func macroArgs(t *testing.T, body string, from, count int) ([]float64, int) {
	t.Helper()
	out := make([]float64, 0, count)
	i := from
	for len(out) < count {
		for i < len(body) && body[i] == ' ' {
			i++
		}
		j := i
		for j < len(body) && strings.IndexByte("0123456789.-", body[j]) >= 0 {
			j++
		}
		v, err := strconv.ParseFloat(body[i:j], 64)
		if err != nil {
			t.Fatalf("macro argument %q: %v", body[from:], err)
		}
		out = append(out, v)
		i = j
	}
	return out, i
}

func decodeAttrs(t *testing.T, block string) Paint {
	t.Helper()
	var p Paint
	for _, kv := range strings.Split(block, ";") {
		eq := strings.IndexByte(kv, '=')
		if eq < 1 {
			continue
		}
		k, v := kv[:eq], kv[eq+1:]
		switch k {
		case "f":
			p.Fill = v
		case "s":
			p.Stroke = v
		case "w":
			p.Width = v
		case "a":
			p.Dash = v
		case "o":
			p.Opacity = v
		default:
			t.Fatalf("unknown attribute %q", k)
		}
	}
	return p
}

func nextMarker(body string, from int) int {
	for i := from; i < len(body); i++ {
		if strings.IndexByte(markers, body[i]) >= 0 {
			return i
		}
	}
	return len(body)
}

// expand turns a shape token back into path data, the same way the module does.
func expand(token string, n []float64) string {
	if token == "O" {
		l, m, arc := num(n[0]-n[2]), num(n[1]), "A"+num(n[2])+" "+num(n[2])+" 0 1 0 "
		return "M" + l + " " + m + arc + num(n[0]+n[2]) + " " + m + arc + l + " " + m + "Z"
	}
	x, y, w, h, r := n[0], n[1], n[2], n[3], n[4]
	if r == 0 {
		return "M" + num(x) + " " + num(y) + "H" + num(x+w) + "V" + num(y+h) + "H" + num(x) + "Z"
	}
	arc := "A" + num(r) + " " + num(r) + " 0 0 1 "
	d := "M" + num(x+r) + " " + num(y)
	if w > 2*r {
		d += "H" + num(x+w-r)
	}
	d += arc + num(x+w) + " " + num(y+r)
	if h > 2*r {
		d += "V" + num(y+h-r)
	}
	d += arc + num(x+w-r) + " " + num(y+h)
	if w > 2*r {
		d += "H" + num(x+r)
	}
	d += arc + num(x) + " " + num(y+h-r)
	if h > 2*r {
		d += "V" + num(y+r)
	}
	return d + arc + num(x+r) + " " + num(y) + "Z"
}

// shipped is the glyph source directory of this package.
func shipped() string { return "core" }

// TestSplitRoundTrip: every shipped glyph survives the payload - the box, the
// glyph paint, the shape count, the paint order and the drawing of every shape.
func TestSplitRoundTrip(t *testing.T) {
	glyphs, err := Scan(shipped())
	if err != nil {
		t.Fatal(err)
	}
	out, err := Encode(glyphs)
	if err != nil {
		t.Fatal(err)
	}
	got := decode(t, string(out))
	if len(got) != len(glyphs) {
		t.Fatalf("decoded %d glyphs, encoded %d", len(got), len(glyphs))
	}
	for name, want := range glyphs {
		have, ok := got[name]
		if !ok {
			t.Errorf("%s: lost in the payload", name)
			continue
		}
		if box := want.ViewBox; box != "" && box != have.ViewBox {
			t.Errorf("%s: viewBox = %q, want %q", name, have.ViewBox, box)
		}
		// A single shape's paint is written as the glyph's: the token cannot be
		// told apart from a glyph level one, so the encoder moves it up.
		single := len(want.Shapes) == 1
		glyph := want.Paint.deviation()
		if single {
			glyph = want.Shapes[0].Paint.over(want.Paint).deviation()
		}
		if glyph != have.Paint {
			t.Errorf("%s: glyph paint = %+v, want %+v", name, have.Paint, glyph)
		}
		if len(have.Shapes) != len(want.Shapes) {
			t.Errorf("%s: %d shapes, want %d", name, len(have.Shapes), len(want.Shapes))
			continue
		}
		for i, sh := range want.Shapes {
			if !sameGeometry(sh.segs, have.Shapes[i].segs) {
				t.Errorf("%s shape %d: the payload draws something else\n src %s\n payload %s",
					name, i, sh.D, have.Shapes[i].D)
			}
			p := Paint{}
			if !single {
				p = sh.Paint.over(want.Paint).deviation().beyond(glyph)
			}
			if p != have.Shapes[i].Paint {
				t.Errorf("%s shape %d: paint = %+v, want %+v", name, i, have.Shapes[i].Paint, p)
			}
		}
	}
}
