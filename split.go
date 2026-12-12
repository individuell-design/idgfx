package idgfx

import (
	"bytes"
	"sort"
	"strings"
)

// The split payload is the registry in one line per glyph: `name|` and then the
// body, in paint order. It replaced a JSON object because a glyph is a list, not
// a set of keys - the braces, the quoted key names and the separators were a
// third of the file, and no compressor gives them back.
//
// Grammar (src/gfx/README.md, decoded by parse() in src/js/idmods/gfx.js):
//
//	line    := name "|" element*
//	element := "~" viewBox              // box without the leading "0 0 "
//	         | "{" attr (";" attr)* "}" // paint; glyph level before the first shape
//	         | "!" [colour] ":"         // fill (default currentColor), stroke none
//	         | "O" cx " " cy " " r      // circle
//	         | "R" x " " y " " w " " h " " r // rounded rect, r=0 for square corners
//	         | pathData                 // exactly what format writes
//	attr    := ("f"|"s"|"w"|"a"|"o") "=" value
//
// An element begins with a marker no path byte can be (~ { ! O R), so the reader
// needs no separator: it scans for the next marker. An empty glyph is `name|`.

// Encode writes the registry: names sorted, one glyph per line, trailing
// newline. A line is stable - a changed glyph is a changed line - and the file is
// 21% smaller than the JSON object it replaces (before compression).
func Encode(glyphs map[string]*Glyph) ([]byte, error) {
	names := make([]string, 0, len(glyphs))
	for name := range glyphs {
		names = append(names, name)
	}
	sort.Strings(names)
	var b bytes.Buffer
	for _, name := range names {
		b.WriteString(name)
		b.WriteByte('|')
		writeGlyph(&b, glyphs[name])
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

// writeGlyph writes one body: the glyph paint, then every shape with the paint
// that deviates from it.
func writeGlyph(b *bytes.Buffer, g *Glyph) {
	if g.ViewBox != "" && g.ViewBox != Preset.ViewBox {
		b.WriteByte('~')
		b.WriteString(strings.TrimPrefix(g.ViewBox, "0 0 "))
	}
	glyph := g.Paint.deviation()
	single := len(g.Shapes) == 1
	if single {
		// One shape cannot say "not like the glyph": a reader would take its
		// token for the glyph's. So the paint goes to the glyph - which is also
		// what lets an attribute the markup carries win over it.
		glyph = g.Shapes[0].Paint.over(g.Paint).deviation()
	}
	writePaint(b, glyph)
	multi := len(g.Shapes) > 1
	if multi && glyph.isZero() {
		// A glyph with several shapes always opens with its paint: an empty
		// block, so the reader can tell it from the first shape's.
		b.WriteString("{}")
	}
	for i, sh := range g.Shapes {
		if multi {
			dev := sh.Paint.over(g.Paint).deviation().beyond(glyph)
			// A shape that follows another one starts with its paint, an empty
			// block when it inherits the glyph's: without it two path data
			// strings would run into one.
			if dev.isZero() && i > 0 {
				b.WriteString("{}")
			} else {
				writePaint(b, dev)
			}
		}
		if sh.macro != "" {
			b.WriteString(sh.macro)
		} else {
			b.WriteString(sh.D)
		}
	}
}

// writePaint writes the paint of a glyph or of a shape, or nothing when it says
// nothing. The two common filled cases get the one character token; everything
// else is the attribute block, keys in schema order.
func writePaint(b *bytes.Buffer, p Paint) {
	if p.isZero() {
		return
	}
	if p.Fill != "" && p.Stroke == "none" && p.Width == "" && p.Dash == "" && p.Opacity == "" {
		b.WriteByte('!')
		if p.Fill != "currentColor" {
			b.WriteString(p.Fill)
			b.WriteByte(':')
		}
		return
	}
	b.WriteByte('{')
	sep := ""
	put := func(key, val string) {
		if val == "" {
			return
		}
		b.WriteString(sep)
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(val)
		sep = ";"
	}
	put("f", p.Fill)
	put("s", p.Stroke)
	put("w", p.Width)
	put("a", p.Dash)
	put("o", p.Opacity)
	b.WriteByte('}')
}
