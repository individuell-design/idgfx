package idgfx

// The framework side of the contract: the shared glyph set travels with this
// module, so a project composes core + its own files instead of copying a
// directory. A project that wants a different set passes its own FS to Compose.

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed core
var coreFS embed.FS

// Core is the framework glyph set (the files under core/), rooted at the files
// themselves. It is the base line of Compose: a file of the same name in the
// project's own directory wins.
var Core fs.FS = mustSub(coreFS, "core")

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		// A missing embedded directory is a broken build of this package, not a
		// runtime condition.
		panic("idgfx: core: " + err.Error())
	}
	return sub
}

// Skip adds names to the set Scan leaves out. The module ships one entry of its
// own (spinner, whose SMIL animation has to live inside the file); a project may
// need another, and the reason is what the build prints.
func Skip(reason string, names ...string) {
	for _, name := range names {
		Skipped[name] = reason
	}
}

// Compose is the glyph set of a project: every glyph of core, then every glyph of
// localDir, where a local file of the same name replaces the core one. An empty
// localDir is a project that only uses the framework set.
func Compose(core fs.FS, localDir string) (map[string]*Glyph, error) {
	out, err := ScanFS(core)
	if err != nil {
		return nil, err
	}
	if localDir == "" {
		return out, nil
	}
	local, err := Scan(localDir)
	if err != nil {
		return nil, err
	}
	for name, g := range local {
		out[name] = g
	}
	return out, nil
}

// Subset keeps the named glyphs of all and drops the rest. A name that does not
// exist is an error: the payload must not silently lose what a page asks for.
func Subset(all map[string]*Glyph, names []string) (map[string]*Glyph, error) {
	out := make(map[string]*Glyph, len(names))
	var missing []string
	for _, name := range names {
		g, ok := all[name]
		if !ok {
			missing = append(missing, name)
			continue
		}
		out[name] = g
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("unknown glyphs: %s", strings.Join(missing, ", "))
	}
	return out, nil
}

// CoreFiles lists the glyph documents of the core set, sorted. The skipped ones
// are in it too: they ship as files even when no payload entry exists.
func CoreFiles() ([]string, error) {
	files, err := fs.Glob(Core, "*.svg")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// Vendor copies the named core documents into dir - the operation that makes a
// project's own set. The module is a copy source, never a build base: a host
// materialises the documents it paints, reviews them, and composes from its own
// directory (so two projects can never disagree about a drawing they did not
// choose). A name the core does not have is an error; re-vendoring after a core
// update overwrites, because that is the point of the call.
func Vendor(names []string, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var missing []string
	for _, name := range names {
		file := name + ".svg"
		data, err := fs.ReadFile(Core, file)
		if err != nil {
			missing = append(missing, name)
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o644); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("unknown core glyphs: %s", strings.Join(missing, ", "))
	}
	return nil
}

// CopyFiles writes every glyph document of src into dir, including the ones Scan
// skips: the files still serve the stylesheet's own chrome (a spinner drawn by
// CSS needs its SMIL animation) and a host that writes a glyph as an image.
func CopyFiles(src fs.FS, dir string) error {
	files, err := fs.Glob(src, "*.svg")
	if err != nil {
		return err
	}
	sort.Strings(files)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, file := range files {
		data, err := fs.ReadFile(src, file)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(file)), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
