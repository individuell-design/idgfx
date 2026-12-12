package idgfx

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Vendor materialises the named core documents: the project's own copy, which is
// what Scan reads afterwards. Only the named ones - a vendor run is a reviewed
// set, not a dump of the module.
func TestVendorWritesTheNamedDocuments(t *testing.T) {
	dir := t.TempDir()
	if err := Vendor([]string{"gear", "check"}, dir); err != nil {
		t.Fatalf("Vendor: %v", err)
	}
	for _, name := range []string{"gear", "check"} {
		got, err := os.ReadFile(filepath.Join(dir, name+".svg"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, err := fs.ReadFile(Core, name+".svg")
		if err != nil {
			t.Fatalf("%s: core: %v", name, err)
		}
		if string(got) != string(want) {
			t.Errorf("%s: vendored bytes differ from the core document", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "logo.svg")); !os.IsNotExist(err) {
		t.Errorf("Vendor wrote a document that was not named")
	}
}

// A name the core does not have is an error: the caller asks for a drawing, not
// for a maybe, and a silent gap would ship a missing box.
func TestVendorRefusesAnUnknownName(t *testing.T) {
	err := Vendor([]string{"does-not-exist"}, t.TempDir())
	if err == nil {
		t.Fatal("Vendor accepted an unknown name")
	}
	if !strings.Contains(err.Error(), "does-not-exist") {
		t.Errorf("error %q does not name the unknown glyph", err)
	}
}
