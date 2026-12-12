// Package idgfx converts SVG glyphs into the payload the browser's gfx module
// paints: one line per glyph, geometry normalised to path data or one of the two
// shape macros, and only the paint that deviates from the preset below. The
// conversion is a build step, exactly like minifying CSS: the *.svg files stay the
// authored (and shipped) source, the payload is the generated artefact.
//
// Two readers share the contract: this package writes the payload, src/js/idmods/
// gfx.js in the idkit repository reads it. README.md is the grammar.
//
// The rule behind every check in here: the painted glyph must look like the file.
// Whatever the payload cannot carry is an error, never a silent drop.
package idgfx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Paint is the presentation of a glyph or of one of its shapes. An empty field
// means "the preset" (see Preset), never "the SVG user agent default": a file
// that paints nothing has to say so, which is what Parse enforces.
//
// The end caps and the join are not part of the schema: the module paints every
// glyph with `round` (Preset), so Parse rejects a source that says otherwise. A
// style="" attribute is not a paint either - it is how the files that the
// stylesheet uses as an image (form chrome) carry their colour, and an image
// document cannot inherit `currentColor` (src/gfx/README.md).
type Paint struct {
	Fill    string // fill
	Stroke  string // stroke
	Width   string // stroke-width, unitless
	Dash    string // stroke-dasharray, blank separated ("none" switches an inherited one off)
	Opacity string // opacity below 1; a shape's own, SVG does not inherit it
}

func (p Paint) isZero() bool { return p == Paint{} }

// over is the paint a shape draws with: its own fields, else the glyph's.
func (p Paint) over(glyph Paint) Paint {
	out := glyph
	out.Opacity = p.Opacity
	if p.Fill != "" {
		out.Fill = p.Fill
	}
	if p.Stroke != "" {
		out.Stroke = p.Stroke
	}
	if p.Width != "" {
		out.Width = p.Width
	}
	if p.Dash != "" {
		out.Dash = p.Dash
	}
	return out
}

// deviation keeps the fields that say something the preset does not: an unset
// field and the preset value are the same statement. It is what the payload
// writes, and the identity two shapes must share to become one path.
func (p Paint) deviation() Paint {
	if p.Fill == Preset.Paint.Fill {
		p.Fill = ""
	}
	if p.Stroke == Preset.Paint.Stroke {
		p.Stroke = ""
	}
	if p.Width == Preset.Paint.Width {
		p.Width = ""
	}
	if p.Dash == "none" {
		p.Dash = ""
	}
	return p
}

// reach is how far a deviation paints beyond the geometry: half the stroke.
func (p Paint) reach() float64 {
	if p.Stroke == "none" {
		return 0
	}
	w := p.Width
	if w == "" {
		w = Preset.Paint.Width
	}
	v, _ := strconv.ParseFloat(w, 64)
	return v / 2
}

// blends reports a deviation whose shapes show where they overlap: a fill (two
// subpaths of one path cancel out where they wind against each other) or an
// opacity (two elements darken where they cross, one path does not).
func (p Paint) blends() bool { return p.Fill != "" || p.Opacity != "" }

// beyond keeps the fields of p that say something base does not. It is how a
// shape says "not like my glyph" instead of repeating the glyph's paint: an
// empty field means "not said", so it never survives the comparison.
func (p Paint) beyond(base Paint) Paint {
	var out Paint
	if p.Fill != base.Fill {
		out.Fill = p.Fill
	}
	if p.Stroke != base.Stroke {
		out.Stroke = p.Stroke
	}
	if p.Width != base.Width {
		out.Width = p.Width
	}
	if p.Dash != base.Dash {
		out.Dash = p.Dash
	}
	if p.Opacity != base.Opacity {
		out.Opacity = p.Opacity
	}
	return out
}

// Shape is one drawn path of a glyph, normalised to path data.
type Shape struct {
	D     string // the d attribute, in the spelling format writes
	Paint Paint  // set only where it deviates from the glyph's own paint

	segs   []seg  // D parsed: what merge joins
	bounds box    // extent of the geometry, without the stroke
	macro  string // "O cx cy r" / "R x y w h r": the one shape token that says it
}

// Glyph is one line of glyphs.txt: the paint shared by its shapes plus the
// paths themselves. Both carry only deviations from Preset, so the common glyph
// encodes as the bare path data (see split.go).
type Glyph struct {
	ViewBox string // "" = Preset.ViewBox
	Paint   Paint  // glyph-level presentation; "" fields = Preset
	Shapes  []Shape
}

// Preset is what a glyph inherits where neither the file nor the payload line
// says otherwise: a 24x24 box stroked in currentColor at 2px with round ends. The
// browser module applies the same values (src/js/idmods/gfx.md).
var Preset = Glyph{
	ViewBox: "0 0 24 24",
	Paint:   Paint{Fill: "none", Stroke: "currentColor", Width: "2"},
}

// Skipped names the files the converter cannot express as path data, with the
// reason the build prints. They stay plain SVG documents: idcss.css paints them
// as form chrome, so nothing is lost.
var Skipped = map[string]string{
	"spinner": "SMIL animation lives inside the file (idcss paints it)",
}

// unsupported lists the attributes that change what a file paints but have no
// field in the payload. A glyph that needs one either gets one (Paint, the
// payload and the module) or stays an image - it must not lose the attribute.
var unsupported = []string{
	"transform", "fill-rule", "clip-rule", "fill-opacity", "stroke-opacity",
	"stroke-dashoffset", "clip-path", "mask", "filter", "paint-order",
	"vector-effect", "display", "visibility",
}

// Parse converts one SVG document into a glyph.
func Parse(name string, src []byte) (*Glyph, error) {
	g, err := parseGlyph(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return g, nil
}

func parseGlyph(src []byte) (*Glyph, error) {
	dec := xml.NewDecoder(bytes.NewReader(src))
	var g *Glyph
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		el := element{name: se.Name.Local, attr: attrs(se.Attr)}
		if g == nil {
			if g, err = el.root(); err != nil {
				return nil, err
			}
			continue
		}
		// A nested start element means the file groups or animates its shapes
		// (<g>, <defs>, <animate>): that cannot become path data.
		sh, err := el.shape()
		if err != nil {
			return nil, err
		}
		g.Shapes = append(g.Shapes, sh)
	}
	if g == nil {
		return nil, errors.New("no <svg> element")
	}
	if len(g.Shapes) > 0 && g.Paint.isZero() {
		return nil, errors.New("declares no fill, stroke or stroke-width at the root - it would silently inherit the preset")
	}
	g.Shapes = merge(g.Shapes, g.Paint)
	return g, nil
}

// element is one start element: its local name and its attributes. The SVG
// namespace URL is dropped on purpose - the files all spell it `xmlns` and only
// the local name matters.
type element struct {
	name string
	attr map[string]string
}

func attrs(in []xml.Attr) map[string]string {
	out := make(map[string]string, len(in))
	for _, a := range in {
		out[a.Name.Local] = a.Value
	}
	return out
}

// root reads the <svg> element: the box and the paint the shapes inherit.
func (el element) root() (*Glyph, error) {
	if el.name != "svg" {
		return nil, fmt.Errorf("root is <%s>, not <svg>", el.name)
	}
	if err := el.carried(); err != nil {
		return nil, err
	}
	if _, ok := el.attr["opacity"]; ok {
		return nil, errors.New("opacity on <svg> fades the glyph as a whole, the payload can only fade a shape: set it there")
	}
	vb, err := viewBox(el.attr["viewBox"])
	if err != nil {
		return nil, err
	}
	p, err := el.paint()
	if err != nil {
		return nil, err
	}
	return &Glyph{ViewBox: vb, Paint: p}, nil
}

// viewBox normalises the box to the spelling of Preset.ViewBox, so "0,0,24,24"
// and "0 0 24.0 24" are the preset and not a deviation worth a key.
func viewBox(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	n, err := numbers(raw)
	if err != nil || len(n) != 4 || n[2] <= 0 || n[3] <= 0 {
		return "", fmt.Errorf("viewBox=%q: want min-x min-y width height with a positive size", raw)
	}
	return num(n[0]) + " " + num(n[1]) + " " + num(n[2]) + " " + num(n[3]), nil
}

// paint reads the presentation of an element, root or shape alike, in one
// spelling per value: the registry compares paints as strings, so "2.0" must
// not differ from the preset's "2" nor "currentcolor" from "currentColor".
func (el element) paint() (Paint, error) {
	p := Paint{Fill: colour(el.attr["fill"]), Stroke: colour(el.attr["stroke"])}
	if raw, ok := el.attr["stroke-width"]; ok {
		v, err := float(raw)
		if err != nil || v < 0 {
			return p, fmt.Errorf("stroke-width=%q: want a unitless number >= 0", raw)
		}
		p.Width = num(v)
	}
	if raw, ok := el.attr["stroke-dasharray"]; ok {
		if p.Dash = strings.TrimSpace(raw); p.Dash != "none" {
			n, err := numbers(raw)
			if err != nil || len(n) == 0 {
				return p, fmt.Errorf("stroke-dasharray=%q: want unitless numbers or none", raw)
			}
			parts := make([]string, len(n))
			for i, v := range n {
				parts[i] = short(v)
			}
			p.Dash = strings.Join(parts, " ")
		}
	}
	if raw, ok := el.attr["opacity"]; ok {
		v, err := float(raw)
		if err != nil || v < 0 || v > 1 {
			return p, fmt.Errorf("opacity=%q: want a number from 0 to 1", raw)
		}
		if v < 1 {
			p.Opacity = short(v)
		}
	}
	return p, nil
}

// colour trims a paint value and spells the two keywords the preset uses the
// way the preset does (CSS keywords are case-insensitive).
func colour(raw string) string {
	s := strings.TrimSpace(raw)
	switch {
	case strings.EqualFold(s, "none"):
		return "none"
	case strings.EqualFold(s, "currentColor"):
		return "currentColor"
	}
	return s
}

// carried rejects what the payload has no field for. The end caps and the join
// are fixed to the module's round ends; the attributes in unsupported change
// the picture in ways the payload cannot say. Either would be a silent difference
// between the file and the painted glyph.
func (el element) carried() error {
	for _, k := range []string{"stroke-linecap", "stroke-linejoin"} {
		if v, ok := el.attr[k]; ok && v != "round" {
			return fmt.Errorf("%s=%q: every glyph is painted with round caps and joins", k, v)
		}
	}
	for _, k := range unsupported {
		if v, ok := el.attr[k]; ok {
			return fmt.Errorf("<%s> %s=%q: the payload cannot carry it, the painted glyph would differ from the file", el.name, k, v)
		}
	}
	return nil
}

// shape converts one basic shape into a path. Every shape, an authored <path>
// included, is parsed and written back by format: that validates the data,
// makes it independent of what it is merged behind (a leading relative moveto
// is absolute, SVG 1.1 §8.3.2 - key.svg lost its shaft at exactly that seam)
// and gives the registry one spelling.
func (el element) shape() (Shape, error) {
	var sh Shape
	if err := el.carried(); err != nil {
		return sh, err
	}
	if v, ok := el.attr["style"]; ok {
		// Only the root may carry a style (the image document's colour). On a
		// shape it would paint the file, and not the glyph.
		return sh, fmt.Errorf("<%s> style=%q: use presentation attributes, a style is not converted", el.name, v)
	}
	var err error
	if sh.Paint, err = el.paint(); err != nil {
		return sh, fmt.Errorf("<%s> %w", el.name, err)
	}
	d, macro, err := el.data()
	if err != nil {
		return sh, fmt.Errorf("<%s> %w", el.name, err)
	}
	if sh.segs, err = parsePath(d); err != nil {
		return sh, fmt.Errorf("<%s> path data %w", el.name, err)
	}
	sh.D, sh.bounds, sh.macro = format(sh.segs), bounds(sh.segs), macro
	return sh, nil
}

// data is the geometry of an element as plain, absolute path data plus, for the
// two shapes the payload has a token for, that token. It may be as verbose as it
// likes: format decides on the spelling.
func (el element) data() (string, string, error) {
	switch el.name {
	case "path":
		if strings.TrimSpace(el.attr["d"]) == "" {
			return "", "", errors.New("without d")
		}
		return el.attr["d"], "", nil
	case "line":
		n, err := el.numbers("x1", "y1", "x2", "y2")
		if err != nil {
			return "", "", err
		}
		return "M" + num(n[0]) + " " + num(n[1]) + "L" + num(n[2]) + " " + num(n[3]), "", nil
	case "polyline", "polygon":
		d, err := el.points()
		return d, "", err
	case "circle", "ellipse":
		return el.ellipse()
	case "rect":
		return el.rect()
	}
	return "", "", errors.New("cannot be converted to path data")
}

// ellipse draws a circle or an ellipse as two half arcs - the standard
// conversion, and the one a stroked circle survives: both halves meet at the
// same two points. <circle> carries r for both axes. Equal radii become the O
// token; an ellipse stays path data.
func (el element) ellipse() (string, string, error) {
	keys := []string{"cx", "cy", "rx", "ry"}
	if el.name == "circle" {
		keys = []string{"cx", "cy", "r", "r"}
	}
	n, err := el.numbers(keys...)
	if err != nil {
		return "", "", err
	}
	cx, cy, rx, ry := n[0], n[1], n[2], n[3]
	if rx <= 0 || ry <= 0 {
		return "", "", errors.New("needs a positive radius: it draws nothing otherwise")
	}
	left, right, mid := num(cx-rx), num(cx+rx), num(cy)
	arc := "A" + num(rx) + " " + num(ry) + " 0 1 0 "
	d := "M" + left + " " + mid + arc + right + " " + mid + arc + left + " " + mid + "Z"
	if rx != ry {
		return d, "", nil
	}
	return d, "O" + num(cx) + " " + num(cy) + " " + num(rx), nil
}

// rect draws a rect, rounded when the file carries rx/ry (which the icon set
// uses for its cards, tables and frames). Equal corners become the R token, a
// rect with two different ones stays path data.
func (el element) rect() (string, string, error) {
	n, err := el.numbers("x", "y", "width", "height")
	if err != nil {
		return "", "", err
	}
	x, y, w, h := n[0], n[1], n[2], n[3]
	if w <= 0 || h <= 0 {
		return "", "", errors.New("needs a positive width and height: it draws nothing otherwise")
	}
	rx, ry, err := el.corner(w, h)
	if err != nil {
		return "", "", err
	}
	var d string
	if rx == 0 || ry == 0 {
		d = "M" + num(x) + " " + num(y) + "H" + num(x+w) + "V" + num(y+h) + "H" + num(x) + "Z"
	} else {
		// A side the corners use up entirely (a pill) has no straight part.
		arc := "A" + num(rx) + " " + num(ry) + " 0 0 1 "
		d = "M" + num(x+rx) + " " + num(y)
		if w > 2*rx {
			d += "H" + num(x+w-rx)
		}
		d += arc + num(x+w) + " " + num(y+ry)
		if h > 2*ry {
			d += "V" + num(y+h-ry)
		}
		d += arc + num(x+w-rx) + " " + num(y+h)
		if w > 2*rx {
			d += "H" + num(x+rx)
		}
		d += arc + num(x) + " " + num(y+h-ry)
		if h > 2*ry {
			d += "V" + num(y+ry)
		}
		d += arc + num(x+rx) + " " + num(y) + "Z"
	}
	if rx != ry {
		return d, "", nil
	}
	macro := "R" + num(x) + " " + num(y) + " " + num(w) + " " + num(h) + " " + num(rx)
	return d, macro, nil
}

// corner resolves rx/ry the way SVG does: a single one sets both, none is a
// square corner, and each is clamped to half of its own side - rx to the
// width, ry to the height.
func (el element) corner(w, h float64) (rx, ry float64, err error) {
	xs, hasX := el.attr["rx"]
	ys, hasY := el.attr["ry"]
	switch {
	case !hasX && !hasY:
		return 0, 0, nil
	case !hasX:
		xs = ys
	case !hasY:
		ys = xs
	}
	if rx, err = float(xs); err != nil {
		return 0, 0, fmt.Errorf("rx: %w", err)
	}
	if ry, err = float(ys); err != nil {
		return 0, 0, fmt.Errorf("ry: %w", err)
	}
	if rx < 0 || ry < 0 {
		return 0, 0, errors.New("rx/ry must not be negative")
	}
	return math.Min(rx, w/2), math.Min(ry, h/2), nil
}

// points converts a polyline/polygon point list into path commands. The list
// may separate with blanks, commas or both ("20,6 9,17").
func (el element) points() (string, error) {
	n, err := numbers(el.attr["points"])
	if err != nil || len(n) < 4 || len(n)%2 != 0 {
		return "", fmt.Errorf("points %q: want at least two x y pairs", el.attr["points"])
	}
	var b strings.Builder
	for i := 0; i < len(n); i += 2 {
		cmd := "L"
		if i == 0 {
			cmd = "M"
		}
		b.WriteString(cmd + num(n[i]) + " " + num(n[i+1]))
	}
	if el.name == "polygon" {
		b.WriteString("Z")
	}
	return b.String(), nil
}

// numbers reads the named attributes in order; an absent one counts as 0,
// which is the SVG default of every coordinate.
func (el element) numbers(keys ...string) ([]float64, error) {
	out := make([]float64, len(keys))
	for i, k := range keys {
		raw, ok := el.attr[k]
		if !ok {
			continue
		}
		v, err := float(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		out[i] = v
	}
	return out, nil
}

// merge joins shapes that paint alike into one path. Two <path>s that draw one
// drawing become one d, and the alternating lines and dots of a slider become
// one path per paint: the module appends one <path> per shape, so grouping is
// what keeps the DOM at one node per paint instead of one per shape
// (options.svg: six shapes, two nodes).
//
// Joining moves a shape: it is painted with its group, below every group that
// follows. So a shape only joins where the picture cannot tell -
//
//   - it touches no shape of a later group (the paint order would flip), and
//   - if its paint blends, it touches no shape of its own group (as subpaths of
//     one path two fills cancel out where they wind against each other, and an
//     opacity no longer adds up).
//
// Otherwise it opens a new group, which is always right: one node more, the
// source order kept. "Touches" is the overlap of the boxes including the
// stroke - too careful at worst.
func merge(shapes []Shape, glyph Paint) []Shape {
	out := make([]Shape, 0, len(shapes))
	var drawn [][]box         // per group, what its shapes cover
	at := make(map[Paint]int) // the newest group of a paint
	for _, sh := range shapes {
		p := sh.Paint.over(glyph).deviation()
		b := sh.bounds.grow(p.reach())
		if i, ok := at[p]; ok && joins(drawn, i, b, p.blends()) {
			out[i].segs = append(out[i].segs, sh.segs...)
			out[i].macro = "" // two shapes are never one macro
			drawn[i] = append(drawn[i], b)
			continue
		}
		at[p] = len(out)
		sh.segs = append([]seg(nil), sh.segs...)
		out = append(out, sh)
		drawn = append(drawn, []box{b})
	}
	for i := range out {
		// One pass over the joined segments: a subpath can then start with a
		// relative moveto, which is safe now that the seam is known.
		out[i].D = format(out[i].segs)
	}
	return out
}

func joins(drawn [][]box, i int, b box, blends bool) bool {
	for _, group := range drawn[i+1:] {
		for _, o := range group {
			if b.overlaps(o) {
				return false
			}
		}
	}
	if blends {
		for _, o := range drawn[i] {
			if b.overlaps(o) {
				return false
			}
		}
	}
	return true
}

// Scan converts every glyph of dir. A missing directory yields an empty
// registry, a skipped file is left out, and an unconvertible file is the
// caller's error: the build must not ship half a glyph set.
func Scan(dir string) (map[string]*Glyph, error) {
	return ScanFS(os.DirFS(dir))
}

// ScanFS converts every glyph of an FS. A directory that cannot be read yields an
// empty set (fs.Glob ignores I/O errors), which keeps a build fixture valid; a
// skipped file is left out. It is what Scan does on a
// directory and what Compose does on the embedded core set.
func ScanFS(fsys fs.FS) (map[string]*Glyph, error) {
	files, err := fs.Glob(fsys, "*.svg")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	out := make(map[string]*Glyph, len(files))
	for _, file := range files {
		name := strings.TrimSuffix(file, ".svg")
		if _, skip := Skipped[name]; skip {
			continue
		}
		src, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		g, err := Parse(name, src)
		if err != nil {
			return nil, err
		}
		out[name] = g
	}
	return out, nil
}

// ScanLoose converts every glyph of a directory that mixes glyph documents with
// pictures — a theme's gfx/ that also holds logo.svg. A document the parser
// rejects lands in the second map with its reason and is left out: a host's media
// directory must not fail a build because it carries an image, and a payload must
// not carry one. Scan and ScanFS stay the strict form for an authored glyph set,
// where a broken document is the caller's error.
func ScanLoose(fsys fs.FS) (map[string]*Glyph, map[string]error, error) {
	files, err := fs.Glob(fsys, "*.svg")
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(files)
	out := make(map[string]*Glyph, len(files))
	rejected := map[string]error{}
	for _, file := range files {
		name := strings.TrimSuffix(file, ".svg")
		if _, skip := Skipped[name]; skip {
			continue
		}
		src, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, nil, err
		}
		g, err := Parse(name, src)
		if err != nil {
			rejected[name] = err
			continue
		}
		out[name] = g
	}
	return out, rejected, nil
}

// Names lists the paintable glyph names of dir, sorted. It is the set a validator
// checks `data-gfx="…"` against.
func Names(dir string) ([]string, error) {
	glyphs, err := Scan(dir)
	if err != nil {
		return nil, err
	}
	return NamesOf(glyphs), nil
}

// NamesOf lists the names of a scanned set, sorted.
func NamesOf(glyphs map[string]*Glyph) []string {
	out := make([]string, 0, len(glyphs))
	for name := range glyphs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
