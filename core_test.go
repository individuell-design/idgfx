package idgfx

// The tests of the module's own surface: the embedded set, the composition rule
// and the two build helpers. The converter's rules are in gfx_test.go,
// path_test.go and split_test.go, and they run against core/ itself.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScanLoose is the mixed directory: a glyph and a picture next to each other.
// The glyph is painted, the picture is reported and left out - a host's media
// directory must not fail because it carries an image.
func TestScanLoose(t *testing.T) {
	dir := t.TempDir()
	glyph, err := os.ReadFile(filepath.Join("core", "gear.svg"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	picture := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M0 0h24v24H0z" fill="#000"/></svg>`)
	if err := os.WriteFile(filepath.Join(dir, "gear.svg"), glyph, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "logo.svg"), picture, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	glyphs, rejected, err := ScanLoose(os.DirFS(dir))
	if err != nil {
		t.Fatalf("ScanLoose: %v", err)
	}
	if _, ok := glyphs["gear"]; !ok {
		t.Fatalf("the glyph is missing: %v", NamesOf(glyphs))
	}
	if _, ok := glyphs["logo"]; ok {
		t.Fatal("a picture must not be in the glyph set")
	}
	if _, ok := rejected["logo"]; !ok {
		t.Fatalf("the picture is not reported: %v", rejected)
	}
	// The strict form still refuses the same directory: that gate stays.
	if _, err := ScanFS(os.DirFS(dir)); err == nil {
		t.Fatal("ScanFS accepted a directory with a picture")
	}
}

// Core is the shipped set: every glyph is paintable except the skipped ones, and
// the files are all there (the stylesheet's own chrome needs them).
func TestCore(t *testing.T) {
	glyphs, err := ScanFS(Core)
	if err != nil {
		t.Fatalf("ScanFS(Core): %v", err)
	}
	if len(glyphs) < 70 {
		t.Fatalf("core glyphs = %d, want the shipped set", len(glyphs))
	}
	for name := range Skipped {
		if _, ok := glyphs[name]; ok {
			t.Errorf("%q is skipped and must not be paintable", name)
		}
	}
	files, err := CoreFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) <= len(glyphs) {
		t.Errorf("core files = %d, paintable = %d: the skipped documents must ship too", len(files), len(glyphs))
	}
}

// A project's own file replaces the core one of the same name, and a new name is
// simply added.
func TestComposeOverride(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Same name as a core glyph, other geometry; plus a name of its own.
	write("gear.svg", `<svg `+`viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M4 4h16"/></svg>`)
	write("brandmark.svg", `<svg `+`viewBox="0 0 24 24" fill="currentColor" stroke="none"><path d="M4 4h16"/></svg>`)

	core, err := ScanFS(Core)
	if err != nil {
		t.Fatal(err)
	}
	composed, err := Compose(Core, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(composed) != len(core)+1 {
		t.Errorf("composed = %d, want core %d + 1 local", len(composed), len(core))
	}
	if d := composed["gear"].Shapes[0].D; d != "M4 4h16" {
		t.Errorf("gear = %q, want the local file to win", d)
	}
	if _, ok := composed["brandmark"]; !ok {
		t.Error("the local-only glyph is missing")
	}
}

// Subset keeps what a page asks for and refuses a name that does not exist.
func TestSubset(t *testing.T) {
	all, err := ScanFS(Core)
	if err != nil {
		t.Fatal(err)
	}
	few, err := Subset(all, []string{"gear", "check"})
	if err != nil {
		t.Fatalf("Subset: %v", err)
	}
	if len(few) != 2 {
		t.Errorf("subset = %d, want 2", len(few))
	}
	if _, err := Subset(all, []string{"gear", "nope"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("Subset(unknown) = %v, want an error naming the glyph", err)
	}
}

// CopyFiles writes the documents of an FS into a directory - skipped ones too.
func TestCopyFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gfx")
	if err := CopyFiles(Core, dir); err != nil {
		t.Fatal(err)
	}
	want, err := CoreFiles()
	if err != nil {
		t.Fatal(err)
	}
	got, err := filepath.Glob(filepath.Join(dir, "*.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Errorf("copied %d files, want %d", len(got), len(want))
	}
	if _, err := os.Stat(filepath.Join(dir, "spinner.svg")); err != nil {
		t.Errorf("a skipped document still ships: %v", err)
	}
}
