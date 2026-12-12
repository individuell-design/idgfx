package idgfx

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// seg is one path command in the form every consumer here wants: absolute, and
// with H and V spelled as L. Parsing into it is what makes two d attributes
// safe to join (a relative command no longer depends on what stands before it)
// and what lets format pick the shortest spelling afterwards.
type seg struct {
	cmd byte       // M L C S Q T A Z
	a   [7]float64 // the first argc[cmd] are its arguments
}

// argc is the number of arguments per command, keyed by the upper-case letter.
var argc = map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'T': 2, 'A': 7, 'Z': 0}

// limit bounds every number the converter reads. A glyph lives in a box of a
// few hundred units; beyond this the 1e-4 grid of num stops being exact, and a
// coordinate out here is a typo, not a drawing.
const limit = 1e6

// parsePath reads SVG path data (SVG 1.1 §8.3). It is the one place path syntax
// is understood: the number forms a minifier writes (".5.5", "1-2", "1e-1"),
// the implicit lineto after a moveto, the repeated command and the arc flags
// that need no separator. Malformed data is an error - it would otherwise
// reach the registry and paint half a glyph.
func parsePath(d string) ([]seg, error) {
	var (
		out          []seg
		x, y, sx, sy float64 // current point and start of the subpath
		cmd          byte    // the command in force, as written
	)
	for i := skipSep(d, 0); i < len(d); i = skipSep(d, i) {
		switch c := d[i]; {
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			cmd = c
			i++
		case cmd == 'M':
			cmd = 'L' // further pairs after a moveto are linetos
		case cmd == 'm':
			cmd = 'l'
		case cmd == 0 || cmd == 'Z' || cmd == 'z':
			return nil, fmt.Errorf("number without a command at offset %d", i)
		}
		up := cmd &^ 0x20
		n, ok := argc[up]
		if !ok {
			return nil, fmt.Errorf("unknown command %q", cmd)
		}
		if len(out) == 0 && up != 'M' {
			return nil, fmt.Errorf("starts with %q, not with a moveto", cmd)
		}
		var a [7]float64
		for k := 0; k < n; k++ {
			i = skipSep(d, i)
			if up == 'A' && (k == 3 || k == 4) { // the flags are one character each
				if i >= len(d) || d[i] != '0' && d[i] != '1' {
					return nil, fmt.Errorf("arc flag at offset %d is not 0 or 1", i)
				}
				a[k] = float64(d[i] - '0')
				i++
				continue
			}
			v, j, ok := scanNumber(d, i)
			if !ok {
				return nil, fmt.Errorf("%q wants %d numbers, argument %d at offset %d is none", cmd, n, k+1, i)
			}
			a[k], i = v, j
		}
		if cmd >= 'a' { // relative: add the current point
			switch up {
			case 'H':
				a[0] += x
			case 'V':
				a[0] += y
			case 'A':
				a[5] += x
				a[6] += y
			default:
				for k := 0; k+1 < n; k += 2 {
					a[k] += x
					a[k+1] += y
				}
			}
		}
		switch up {
		case 'H':
			a[1], up = y, 'L'
		case 'V':
			a[0], a[1], up = x, a[0], 'L'
		}
		if up == 'Z' {
			x, y = sx, sy
		} else {
			x, y = a[argc[up]-2], a[argc[up]-1]
		}
		if up == 'M' {
			sx, sy = x, y
		}
		out = append(out, seg{up, a})
	}
	if len(out) == 0 {
		return nil, errors.New("is empty")
	}
	return out, nil
}

// format writes path data in its shortest spelling: per command the shorter of
// the absolute and the relative form, h/v for an axis-parallel line, no letter
// where the command repeats, no separator where the grammar needs none and no
// leading zero. The registry is read by the browser's parser only, so it can
// use everything that parser accepts.
//
// The numbers go through the 1e-4 grid of num. x and y follow the point the
// written data has reached, not the exact one, so the rounding of a relative
// command never adds up: every written point stays within half a grid step of
// its source.
func format(segs []seg) string {
	var (
		b            strings.Builder
		x, y, sx, sy float64
		prev         byte   // the command written last
		last         string // its last number, to decide on the separator
	)
	for i, s := range segs {
		if s.cmd == 'Z' {
			b.WriteByte('z')
			x, y, prev, last = sx, sy, 'z', ""
			continue
		}
		n := argc[s.cmd]
		abs, rel := s.a, s.a
		if s.cmd == 'A' {
			rel[5] -= x
			rel[6] -= y
		} else {
			for k := 0; k < n; k += 2 {
				rel[k] -= x
				rel[k+1] -= y
			}
		}
		cmd, lo, hi := s.cmd, 0, n
		if cmd == 'L' {
			switch dx, dy := round4(rel[0]), round4(rel[1]); {
			case dy == 0 && dx != 0:
				cmd, hi = 'H', 1
			case dx == 0 && dy != 0:
				cmd, lo = 'V', 1
			}
		}
		as, alast := spell(prev, last, cmd, abs[lo:hi])
		rs, rlast := spell(prev, last, cmd|0x20, rel[lo:hi])
		// A tie goes to the relative form: equal offsets repeat across a glyph
		// set far more often than equal positions, which is what gzip and
		// brotli feed on. A moveto stays absolute unless it is really shorter,
		// so a subpath keeps an anchor a reader can find in the box.
		useRel := i > 0 && (len(rs) < len(as) || len(rs) == len(as) && cmd != 'M')
		tx, ty := round4(abs[n-2]), round4(abs[n-1])
		if useRel {
			b.WriteString(rs)
			prev, last = cmd|0x20, rlast
			tx, ty = x+round4(rel[n-2]), y+round4(rel[n-1])
		} else {
			b.WriteString(as)
			prev, last = cmd, alast
		}
		switch cmd {
		case 'H':
			x = tx
		case 'V':
			y = ty
		default:
			x, y = tx, ty
		}
		if cmd == 'M' {
			sx, sy = x, y
		}
	}
	return b.String()
}

// spell writes one command after prev and reports the last number written. The
// letter is left out where the grammar implies it: the same command again, or a
// lineto right after a moveto.
func spell(prev byte, last string, cmd byte, args []float64) (string, string) {
	var b strings.Builder
	implied := cmd == prev && cmd != 'M' && cmd != 'm' ||
		cmd == 'L' && prev == 'M' || cmd == 'l' && prev == 'm'
	if !implied {
		b.WriteByte(cmd)
		last = ""
	}
	arc := cmd == 'A' || cmd == 'a'
	for i, v := range args {
		if arc && (i == 3 || i == 4) {
			// "0 01" - a flag is one character, so nothing has to separate it
			// from the second flag or from the number behind that.
			if i == 3 {
				b.WriteByte(' ')
			}
			b.WriteByte('0' + byte(v))
			last = ""
			continue
		}
		s := short(v)
		// A sign always starts a new number, and so does a second dot.
		if last != "" && s[0] != '-' && !(s[0] == '.' && strings.Contains(last, ".")) {
			b.WriteByte(' ')
		}
		b.WriteString(s)
		last = s
	}
	return b.String(), last
}

// pack rewrites one d attribute into the spelling format writes.
func pack(d string) (string, error) {
	segs, err := parsePath(d)
	if err != nil {
		return "", err
	}
	return format(segs), nil
}

// round4 puts v on the 1e-4 grid every written number lives on.
func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }

// num formats a coordinate the way the sources write it: no exponent, no
// trailing zeros, no unit. The 1e-4 step drops the noise of the arithmetic
// behind a converted shape (58.3-50.6 is 7.699999999999996 in float64) without
// touching a coordinate an author can write.
func num(v float64) string {
	v = round4(v)
	if v == 0 {
		return "0" // not "-0", which is what -0.00001 rounds to
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// short is num without the leading zero: ".5" and "-.5".
func short(v float64) string {
	s := num(v)
	switch {
	case strings.HasPrefix(s, "0."):
		return s[1:]
	case strings.HasPrefix(s, "-0."):
		return "-" + s[2:]
	}
	return s
}

func isSep(c rune) bool { return c == ' ' || c == ',' || c == '\t' || c == '\r' || c == '\n' }

func skipSep(s string, i int) int {
	for i < len(s) && isSep(rune(s[i])) {
		i++
	}
	return i
}

// scanNumber reads one SVG number at s[i:]: sign, digits with an optional
// fraction, optional exponent. It stops where the number ends, which is what
// splits "1.5.5" into 1.5 and .5 and "1-2" into 1 and -2. Anything
// strconv.ParseFloat would also take but SVG does not (NaN, Inf, hex) is no
// number here.
func scanNumber(s string, i int) (float64, int, bool) {
	start, digits := i, 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		digits++
	}
	if i < len(s) && s[i] == '.' {
		for i++; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
			digits++
		}
	}
	if digits == 0 {
		return 0, start, false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if j < len(s) && s[j] >= '0' && s[j] <= '9' {
			for ; j < len(s) && s[j] >= '0' && s[j] <= '9'; j++ {
			}
			i = j
		}
	}
	v, err := strconv.ParseFloat(s[start:i], 64)
	if err != nil || math.Abs(v) > limit {
		return 0, start, false
	}
	return v, i, true
}

// numbers reads a list of numbers separated by blanks, commas or just a sign:
// a points attribute, a viewBox, a dash array.
func numbers(s string) ([]float64, error) {
	var out []float64
	for i := skipSep(s, 0); i < len(s); i = skipSep(s, i) {
		v, j, ok := scanNumber(s, i)
		if !ok {
			return nil, fmt.Errorf("%q is no list of numbers", s)
		}
		out, i = append(out, v), j
	}
	return out, nil
}

// float reads an attribute that is exactly one number.
func float(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	v, n, ok := scanNumber(s, 0)
	if !ok || n != len(s) {
		return 0, fmt.Errorf("%q is no number", raw)
	}
	return v, nil
}

// box is an axis-parallel extent. It only ever answers "can these two shapes
// touch?", so it may be too large but never too small.
type box struct{ x0, y0, x1, y1 float64 }

func (b *box) add(x, y float64) {
	b.x0, b.y0 = math.Min(b.x0, x), math.Min(b.y0, y)
	b.x1, b.y1 = math.Max(b.x1, x), math.Max(b.y1, y)
}

func (b box) grow(m float64) box { return box{b.x0 - m, b.y0 - m, b.x1 + m, b.y1 + m} }

func (b box) overlaps(o box) bool {
	return b.x0 < o.x1 && o.x0 < b.x1 && b.y0 < o.y1 && o.y0 < b.y1
}

// bounds is the extent of the geometry, without the stroke. A curve counts
// with its control points (it cannot leave their hull) and an arc with its
// whole ellipse.
func bounds(segs []seg) box {
	b := box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	var (
		x, y, sx, sy float64
		cx, cy       float64 // last control point: S and T mirror it
		prev         byte
	)
	for _, s := range segs {
		a := s.a
		switch s.cmd {
		case 'Z':
			x, y = sx, sy
		case 'M':
			x, y, sx, sy = a[0], a[1], a[0], a[1]
		case 'L':
			x, y = a[0], a[1]
		case 'C':
			b.add(a[0], a[1])
			b.add(a[2], a[3])
			cx, cy, x, y = a[2], a[3], a[4], a[5]
		case 'S':
			if prev == 'C' || prev == 'S' {
				b.add(2*x-cx, 2*y-cy)
			}
			b.add(a[0], a[1])
			cx, cy, x, y = a[0], a[1], a[2], a[3]
		case 'Q':
			b.add(a[0], a[1])
			cx, cy, x, y = a[0], a[1], a[2], a[3]
		case 'T':
			if prev == 'Q' || prev == 'T' {
				cx, cy = 2*x-cx, 2*y-cy
			} else {
				cx, cy = x, y
			}
			b.add(cx, cy)
			x, y = a[0], a[1]
		case 'A':
			e := ellipseBox(x, y, a)
			b.add(e.x0, e.y0)
			b.add(e.x1, e.y1)
			x, y = a[5], a[6]
		}
		b.add(x, y)
		prev = s.cmd
	}
	return b
}

// ellipseBox is the extent of the full ellipse an arc from (x1,y1) lies on:
// the centre from the endpoint form (SVG 1.1 F.6.5), plus the half extents of
// the rotated ellipse.
func ellipseBox(x1, y1 float64, a [7]float64) box {
	rx, ry, x2, y2 := math.Abs(a[0]), math.Abs(a[1]), a[5], a[6]
	if rx == 0 || ry == 0 { // degenerates to a straight line
		return box{math.Min(x1, x2), math.Min(y1, y2), math.Max(x1, x2), math.Max(y1, y2)}
	}
	sin, cos := math.Sincos(a[2] * math.Pi / 180)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	px, py := cos*dx+sin*dy, -sin*dx+cos*dy
	if l := px*px/(rx*rx) + py*py/(ry*ry); l > 1 { // radii too small: scaled up
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	k := 0.0
	if den := rx*rx*py*py + ry*ry*px*px; den > 0 {
		k = math.Sqrt(math.Max(0, (rx*rx*ry*ry-den)/den))
	}
	if a[3] == a[4] {
		k = -k
	}
	qx, qy := k*rx*py/ry, -k*ry*px/rx
	cx, cy := cos*qx-sin*qy+(x1+x2)/2, sin*qx+cos*qy+(y1+y2)/2
	ex := math.Sqrt(rx*rx*cos*cos + ry*ry*sin*sin)
	ey := math.Sqrt(rx*rx*sin*sin + ry*ry*cos*cos)
	return box{cx - ex, cy - ey, cx + ex, cy + ey}
}
