package idgfx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// standard is the root attribute set 71 of the 79 shipped glyphs declare.
const standard = `xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"`

// filled is the paint of a shape that is a solid area instead of an outline.
const filled = `fill="currentColor" stroke="none"`

func mustParse(t *testing.T, body string) *Glyph {
	t.Helper()
	g, err := Parse("t", []byte(body))
	if err != nil {
		t.Fatalf("Parse(%q): %v", body, err)
	}
	return g
}

// encode is the payload body of one glyph, the `name|` prefix stripped: what the
// browser module reads back (internal/gfx/split.go).
func encode(t *testing.T, g *Glyph) string {
	t.Helper()
	out, err := Encode(map[string]*Glyph{"x": g})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	return strings.TrimSuffix(strings.TrimPrefix(string(out), "x|"), "\n")
}

// draws asserts the geometry of a shape against plain reference path data, so a
// case states what is drawn and not how format happens to spell it.
func draws(t *testing.T, sh Shape, want string) {
	t.Helper()
	if !sameGeometry(mustPath(t, sh.D), mustPath(t, want)) {
		t.Errorf("d = %q, want the drawing of %q", sh.D, want)
	}
}

func TestParseBasicShapes(t *testing.T) {
	for _, tc := range []struct {
		name, shape, want string
	}{
		{"path", `<path d="M12 4v15"/>`, "M12 4v15"},
		{"line", `<line x1="4" y1="7" x2="20" y2="7"/>`, "M4 7h16"},
		{"polyline", `<polyline points="20 6 9 17 4 12"/>`, "M20 6 9 17l-5-5"},
		{"polyline-commas", `<polyline points="20,6 9,17 4,12"/>`, "M20 6 9 17l-5-5"},
		{"polygon", `<polygon points="12 2 20 20 4 20"/>`, "M12 2l8 18H4z"},
		{"circle", `<circle cx="12" cy="12" r="3"/>`, "M9 12a3 3 0 106 0 3 3 0 10-6 0z"},
		{"ellipse", `<ellipse cx="5" cy="5" rx="5" ry="5"/>`, "M0 5a5 5 0 1010 0A5 5 0 100 5z"},
		{"rect", `<rect x="3" y="4" width="18" height="16"/>`, "M3 4h18v16H3z"},
		{"rect-round", `<rect x="3" y="4" width="18" height="16" rx="2"/>`,
			"M5 4h14a2 2 0 012 2v12a2 2 0 01-2 2H5a2 2 0 01-2-2V6a2 2 0 012-2z"},
		{"rect-both-radii", `<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/>`,
			"M10 8h10a2 2 0 012 2v10a2 2 0 01-2 2H10a2 2 0 01-2-2V10a2 2 0 012-2z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := mustParse(t, `<svg `+standard+`>`+tc.shape+`</svg>`)
			if len(g.Shapes) != 1 || g.Shapes[0].D != tc.want {
				t.Fatalf("d = %q, want %q", g.Shapes[0].D, tc.want)
			}
		})
	}
}

// SVG clamps rx to half the width and ry to half the height - each to its own
// side. A single rx on a flat rect therefore gives elliptical corners, and a
// side the corners use up has no straight part left.
func TestParseRectCorners(t *testing.T) {
	flat := mustParse(t, `<svg `+standard+`><rect x="2" y="7" width="20" height="10" rx="8"/></svg>`)
	draws(t, flat.Shapes[0], "M10 7H14A8 5 0 0 1 22 12A8 5 0 0 1 14 17H10A8 5 0 0 1 2 12A8 5 0 0 1 10 7Z")
	pill := mustParse(t, `<svg `+standard+`><rect x="2" y="8" width="20" height="8" rx="12"/></svg>`)
	draws(t, pill.Shapes[0], "M12 8A10 4 0 0 1 22 12A10 4 0 0 1 12 16A10 4 0 0 1 2 12A10 4 0 0 1 12 8Z")
}

// Adjacent shapes with the same paint merge into one d, which is what keeps the
// common entry a bare string.
func TestParseMergesPlainShapes(t *testing.T) {
	g := mustParse(t, `<svg `+standard+`><path d="M12 4v15"/><path d="M19 12l-7 7-7-7"/></svg>`)
	if len(g.Shapes) != 1 {
		t.Fatalf("shapes = %d, want 1", len(g.Shapes))
	}
	if want := "M12 4v15m7-7-7 7-7-7"; g.Shapes[0].D != want {
		t.Errorf("d = %q, want %q", g.Shapes[0].D, want)
	}
}

func TestEncodeCompact(t *testing.T) {
	g := mustParse(t, `<svg `+standard+`><polyline points="20 6 9 17 4 12"/></svg>`)
	if got, want := encode(t, g), `M20 6 9 17l-5-5`; got != want {
		t.Errorf("compact = %s, want %s", got, want)
	}
}

// One value has one spelling, or a preset written differently would cost bytes.
func TestEncodeCompactNormalises(t *testing.T) {
	g := mustParse(t, `<svg viewBox="0,0 24.0 24" fill="NONE" stroke="currentcolor" stroke-width="2.0" stroke-dasharray="none" stroke-linecap="round" stroke-linejoin="round"><path d="M4 4h16" opacity="1"/></svg>`)
	if got, want := encode(t, g), `M4 4h16`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestEncodeDeviation(t *testing.T) {
	// play.svg: filled plus stroked - one key deviates from the preset.
	play := mustParse(t, `<svg viewBox="0 0 24 24" fill="currentColor" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 5.5v13l11-6.5z"/></svg>`)
	if got, want := encode(t, play), `{f=currentColor}M8 5.5v13L19 12z`; got != want {
		t.Errorf("play = %s, want %s", got, want)
	}
	// check.svg: the token stroke lives in a root style, which is the paint of
	// the image document (the CSS chrome), not of the markup glyph - inside the
	// page the glyph inherits `color`, so the body is the bare path data.
	check := mustParse(t, `<svg viewBox="0 0 24 24" fill="none" style="stroke: var(--c-success, #2e9e61)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="4 12 9 17 20 6"/></svg>`)
	if got, want := encode(t, check), `M4 12l5 5L20 6`; got != want {
		t.Errorf("check = %s, want %s", got, want)
	}
	// passkey.svg: its own box, filled only - the two token spellings.
	pk := mustParse(t, `<svg viewBox="0 0 100 100" fill="currentColor" stroke="none"><path d="M10 10h80v80H10z"/></svg>`)
	if got, want := encode(t, pk), `~100 100!M10 10h80v80H10z`; got != want {
		t.Errorf("passkey = %s, want %s", got, want)
	}
	// logo.svg: a fill no token covers.
	logo := mustParse(t, `<svg viewBox="0 0 24 24" fill="var(--c-brand)" stroke="none"><path d="M4 4h16v16H4z"/></svg>`)
	if got, want := encode(t, logo), `!var(--c-brand):M4 4h16v16H4z`; got != want {
		t.Errorf("logo = %s, want %s", got, want)
	}
}

// What a file paints has to arrive: frame.svg is a dashed box and sepia.svg a
// faded half. Both were dropped once, which made frame solid and sepia the
// exact copy of gray.
func TestEncodeDashAndOpacity(t *testing.T) {
	frame := mustParse(t, `<svg `+standard+`><rect x="3.5" y="3.5" width="17" height="17" rx="2" stroke-dasharray="4, 3.5"/></svg>`)
	if got, want := encode(t, frame), `{a=4 3.5}R3.5 3.5 17 17 2`; got != want {
		t.Errorf("frame = %s, want %s", got, want)
	}
	sepia := mustParse(t, `<svg `+standard+`><circle cx="12" cy="12" r="9"/><path d="M12 3a9 9 0 0 0 0 18z" `+filled+` opacity=".45"/></svg>`)
	want := `{}O12 12 9{f=currentColor;s=none;o=.45}M12 3a9 9 0 000 18z`
	if got := encode(t, sepia); got != want {
		t.Errorf("sepia = %s, want %s", got, want)
	}
}

// A glyph whose shapes paint differently carries them in paint order, each with
// the paint it deviates with.
func TestEncodeShapes(t *testing.T) {
	g := mustParse(t, `<svg `+standard+`><line x1="3" y1="6" x2="21" y2="6"/><circle cx="9" cy="6" r="2.8" `+filled+`/></svg>`)
	if got, want := encode(t, g), `{}M3 6h18!O9 6 2.8`; got != want {
		t.Errorf("line plus dot = %s, want %s", got, want)
	}
}

// An initial `m` is absolute (SVG 1.1 §8.3.2). Merged behind another subpath it
// would be read relative to the previous end point and leave the box - key.svg's
// shaft and teeth are the case.
func TestParseAbsoluteLeadingMove(t *testing.T) {
	g := mustParse(t, `<svg `+standard+`><circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6"/><path d="m15.5 7.5 3 3L22 7l-3-3"/></svg>`)
	if len(g.Shapes) != 1 {
		t.Fatalf("shapes = %d, want 1", len(g.Shapes))
	}
	draws(t, g.Shapes[0], "M2 15.5A5.5 5.5 0 1 0 13 15.5A5.5 5.5 0 1 0 2 15.5Z M21 2L11.4 11.6 M15.5 7.5L18.5 10.5L22 7L19 4")
}

// The same seam with the numbers a minifier writes: ".5.5" is two numbers, and
// "1.5.5" is 1.5 and .5. A scanner that takes them for one must not fall back
// to the relative spelling - that is the key.svg bug again, without a message.
func TestParseLeadingMoveMinified(t *testing.T) {
	for _, tc := range []struct{ d, want string }{
		{"m.5.5 3 3", "M2 2L6 2 M.5 .5L3.5 3.5"},
		{"m1.5.5-1 3", "M2 2L6 2 M1.5 .5L.5 3.5"},
		{"m10-5h2", "M2 2L6 2 M10 -5L12 -5"},
	} {
		g := mustParse(t, `<svg `+standard+`><path d="M2 2h4"/><path d="`+tc.d+`"/></svg>`)
		if len(g.Shapes) != 1 {
			t.Fatalf("%s: shapes = %d, want 1", tc.d, len(g.Shapes))
		}
		draws(t, g.Shapes[0], tc.want)
	}
}

// An inner m is relative to the point before it and keeps that meaning
// (passkey.svg): the second subpath starts at 43-19.6, 80.4+48.1.
func TestParseInnerRelativeMove(t *testing.T) {
	g := mustParse(t, `<svg `+standard+`><path d="M43 80.4h4.8v4.8H43zm-19.6 48.1h5"/></svg>`)
	draws(t, g.Shapes[0], "M43 80.4L47.8 80.4L47.8 85.2L43 85.2Z M23.4 128.5L28.4 128.5")
}

// Shapes that alternate between two paints group into one path per paint - the
// module appends one <path> per entry, so options stays two DOM nodes.
func TestEncodeGroupsByPaint(t *testing.T) {
	g := mustParse(t, `<svg `+standard+`><line x1="3" y1="6" x2="21" y2="6"/><circle cx="9" cy="6" r="2.8" `+filled+`/><line x1="3" y1="12" x2="21" y2="12"/><circle cx="15" cy="12" r="2.8" `+filled+`/></svg>`)
	want := `{}M3 6h18M3 12h18!` +
		`M6.2 6a2.8 2.8 0 105.6 0A2.8 2.8 0 106.2 6zm6 6a2.8 2.8 0 105.6 0 2.8 2.8 0 10-5.6 0z`
	if got := encode(t, g); got != want {
		t.Errorf("options = %s, want %s", got, want)
	}
}

// Grouping moves a shape below every group after its own. Where it lies on one
// of their shapes the picture would change, so it opens a group of its own.
func TestMergeKeepsPaintOrder(t *testing.T) {
	const box, dot = `<rect x="2" y="2" width="8" height="8"/>`, `<circle cx="6" cy="6" r="3" ` + filled + `/>`
	over := mustParse(t, `<svg `+standard+`>`+box+dot+`<line x1="4" y1="6" x2="20" y2="6"/></svg>`)
	if len(over.Shapes) != 3 {
		t.Errorf("a line across the dot: %d groups, want 3 (it is painted on top): %s", len(over.Shapes), encode(t, over))
	}
	apart := mustParse(t, `<svg `+standard+`>`+box+dot+`<line x1="4" y1="20" x2="20" y2="20"/></svg>`)
	if len(apart.Shapes) != 2 {
		t.Errorf("a line away from the dot: %d groups, want 2: %s", len(apart.Shapes), encode(t, apart))
	}
}

// Two fills in one path cancel out where they wind against each other - and a
// converted circle winds against a converted rect. Overlapping fills therefore
// stay two paths; the same goes for a faded shape, which would stop adding up.
func TestMergeKeepsOverlappingFills(t *testing.T) {
	const tile = `<rect x="2" y="2" width="10" height="10" ` + filled + `/>`
	for _, tc := range []struct {
		name, second string
		want         int
	}{
		{"overlapping", `<circle cx="12" cy="12" r="4" ` + filled + `/>`, 2},
		{"apart", `<circle cx="19" cy="19" r="3" ` + filled + `/>`, 1},
	} {
		g := mustParse(t, `<svg `+standard+`>`+tile+tc.second+`</svg>`)
		if len(g.Shapes) != tc.want {
			t.Errorf("%s fills: %d groups, want %d: %s", tc.name, len(g.Shapes), tc.want, encode(t, g))
		}
	}
	faded := mustParse(t, `<svg `+standard+`><path d="M4 12h16" opacity=".5"/><path d="M12 4v16" opacity=".5"/></svg>`)
	if len(faded.Shapes) != 2 {
		t.Errorf("crossing faded strokes: %d groups, want 2: %s", len(faded.Shapes), encode(t, faded))
	}
}

// One paint needs no p list, even where the shapes deviate from the preset: the
// deviation belongs to the glyph (more-h.svg, kebab.svg).
func TestEncodeOnePaint(t *testing.T) {
	g := mustParse(t, `<svg `+standard+`><circle cx="4.5" cy="12" r="2.5" `+filled+`/><circle cx="12" cy="12" r="2.5" `+filled+`/></svg>`)
	want := `!M2 12a2.5 2.5 0 105 0 2.5 2.5 0 10-5 0zm7.5 0a2.5 2.5 0 105 0 2.5 2.5 0 10-5 0z`
	if got := encode(t, g); got != want {
		t.Errorf("more-h = %s, want %s", got, want)
	}
}

func TestParseEmpty(t *testing.T) {
	if got := encode(t, mustParse(t, `<svg></svg>`)); got != "" {
		t.Errorf("empty glyph = %q, want an empty body", got)
	}
}

func TestParseRejects(t *testing.T) {
	shape := func(s string) string { return `<svg ` + standard + `>` + s + `</svg>` }
	for _, tc := range []struct{ name, body string }{
		{"group", shape(`<g><path d="M4 4h16"/></g>`)},
		{"malformed", `<svg ` + standard + `><path d="M4 4h16"`},
		{"no-paint", `<svg viewBox="0 0 24 24"><path d="M4 4h16"/></svg>`},
		{"no-svg", `<html></html>`},
		{"bad-number", shape(`<circle cx="a" cy="2" r="3"/>`)},
		{"bad-points", shape(`<polyline points="1 2 3"/>`)},
		{"no-d", shape(`<path/>`)},
		{"cap", shape(`<path d="M4 4h16" stroke-linecap="butt"/>`)},
		{"join", shape(`<path d="M4 4h16" stroke-linejoin="miter"/>`)},
		// Numbers strconv takes and SVG does not: they would be written as is.
		{"nan", shape(`<circle cx="NaN" cy="2" r="3"/>`)},
		{"inf", shape(`<circle cx="2" cy="2" r="Inf"/>`)},
		{"unit", shape(`<circle cx="2px" cy="2" r="3"/>`)},
		// Shapes that draw nothing: a forgotten attribute, not a glyph.
		{"no-radius", shape(`<circle cx="12" cy="12"/>`)},
		{"no-height", shape(`<rect x="2" y="2" width="8"/>`)},
		{"negative-corner", shape(`<rect x="2" y="2" width="8" height="8" rx="-1"/>`)},
		// Path data is read, not passed through.
		{"bad-d", shape(`<path d="M4 4h"/>`)},
		{"no-moveto", shape(`<path d="L4 4"/>`)},
		// What an entry cannot say must not get lost on the way.
		{"transform", shape(`<path d="M4 4h16" transform="rotate(45)"/>`)},
		{"fill-rule", shape(`<path d="M4 4h16v16z" fill="currentColor" fill-rule="evenodd"/>`)},
		{"root-transform", `<svg ` + standard + ` transform="scale(2)"><path d="M4 4h16"/></svg>`},
		{"root-opacity", `<svg ` + standard + ` opacity=".5"><path d="M4 4h16"/></svg>`},
		{"shape-style", shape(`<path d="M4 4h16" style="stroke: red"/>`)},
		{"width-unit", shape(`<path d="M4 4h16" stroke-width="2px"/>`)},
		{"bad-opacity", shape(`<path d="M4 4h16" opacity="45%"/>`)},
		{"bad-dash", shape(`<path d="M4 4h16" stroke-dasharray="4px"/>`)},
		{"bad-viewbox", `<svg viewBox="0 0 24" fill="none"><path d="M4 4h16"/></svg>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if g, err := Parse("t", []byte(tc.body)); err == nil {
				t.Fatalf("Parse(%s) = %s, want an error", tc.body, encode(t, g))
			}
		})
	}
}

func TestScanSkipsAndStable(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"check.svg":   `<svg ` + standard + `><polyline points="20 6 9 17 4 12"/></svg>`,
		"menu.svg":    `<svg ` + standard + `><line x1="4" y1="7" x2="20" y2="7"/></svg>`,
		"spinner.svg": `<svg ` + standard + `><g><circle cx="12" cy="12" r="9"/></g></svg>`,
		"README.md":   "not a glyph",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	glyphs, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(glyphs) != 2 {
		t.Fatalf("glyphs = %d, want 2 (spinner is skipped, README.md ignored)", len(glyphs))
	}
	if _, ok := glyphs["spinner"]; ok {
		t.Error("spinner must not be in the registry")
	}
	names, err := Names(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "check,menu" {
		t.Errorf("Names = %v, want [check menu]", names)
	}
	a, err := Encode(glyphs)
	if err != nil {
		t.Fatal(err)
	}
	// A re-scan of the same tree must produce the same bytes (byte-stable).
	again, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Encode(again)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Errorf("Encode is not stable:\n%s\n%s", a, b)
	}
	// One glyph per line and not a byte more.
	if want := "check|M20 6 9 17l-5-5\nmenu|M4 7h16\n"; string(a) != want {
		t.Errorf("Encode = %q, want %q", a, want)
	}
}

func TestEncodeEmpty(t *testing.T) {
	out, err := Encode(map[string]*Glyph{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Errorf("Encode(empty) = %q, want no bytes", out)
	}
}

func TestScanMissingDir(t *testing.T) {
	glyphs, err := Scan(filepath.Join(t.TempDir(), "nope"))
	if err != nil {
		t.Fatalf("Scan(absent dir): %v", err)
	}
	if len(glyphs) != 0 {
		t.Errorf("glyphs = %d, want 0", len(glyphs))
	}
}

// Every shipped glyph must convert - the build ships the result, so a glyph the
// converter cannot express is a broken build, not a warning.
func TestRealGlyphSet(t *testing.T) {
	dir := "core"
	names, err := Names(dir)
	if err != nil {
		t.Fatalf("Names(%s): %v", dir, err)
	}
	if len(names) < 70 {
		t.Fatalf("glyphs = %d, want the shipped set", len(names))
	}
	for _, n := range names {
		if _, skip := Skipped[n]; skip {
			t.Errorf("%q is skipped and must not be paintable", n)
		}
	}
	glyphs, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Encode(glyphs)
	if err != nil {
		t.Fatal(err)
	}
	// One line per glyph, sorted, and every line decodable: the module reads it.
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(names) {
		t.Fatalf("payload lines = %d, want %d", len(lines), len(names))
	}
	for i, name := range names {
		if !strings.HasPrefix(lines[i], name+"|") {
			t.Errorf("line %d = %.24q, want %q", i, lines[i], name+"|")
		}
	}
	decoded := decode(t, string(out))
	if len(decoded) != len(names) {
		t.Errorf("payload glyphs = %d, want %d", len(decoded), len(names))
	}
	// What is written must read back as what was parsed.
	for name, g := range glyphs {
		for i, sh := range g.Shapes {
			if back := decoded[name].Shapes[i].segs; !sameGeometry(sh.segs, back) {
				t.Errorf("%s shape %d: payload redraws %q differently", name, i, sh.D)
			}
		}
	}
}
