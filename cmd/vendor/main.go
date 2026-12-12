// Command vendor copies core glyph documents into a project's own gfx directory.
//
// Glyphs belong to the project that paints them: this module is a copy source,
// never a build base. Run the command once to materialise the set a repository
// reviews and commits, then compose from that directory.
//
//	go run github.com/individuell-design/idgfx/cmd/vendor -dir static/gfx/svg -all
//	go run github.com/individuell-design/idgfx/cmd/vendor -dir static/gfx/svg -names gear,check,logo
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/individuell-design/idgfx"
)

func main() {
	dir := flag.String("dir", "", "target directory (for example static/gfx/svg)")
	names := flag.String("names", "", "comma-separated glyph names")
	all := flag.Bool("all", false, "copy the whole core set")
	flag.Parse()

	if *dir == "" {
		fmt.Fprintln(os.Stderr, "vendor: -dir is required")
		os.Exit(2)
	}
	if *all == (*names != "") {
		fmt.Fprintln(os.Stderr, "vendor: pass either -all or -names")
		os.Exit(2)
	}

	list := splitNames(*names)
	if *all {
		files, err := idgfx.CoreFiles()
		if err != nil {
			fmt.Fprintln(os.Stderr, "vendor:", err)
			os.Exit(1)
		}
		list = list[:0]
		for _, file := range files {
			list = append(list, strings.TrimSuffix(file, ".svg"))
		}
	}

	if err := idgfx.Vendor(list, *dir); err != nil {
		fmt.Fprintln(os.Stderr, "vendor:", err)
		os.Exit(1)
	}
	fmt.Printf("vendor: %d documents into %s\n", len(list), *dir)
}

// splitNames splits a comma list, dropping blanks.
func splitNames(s string) []string {
	out := []string{}
	for _, name := range strings.Split(s, ",") {
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	return out
}
