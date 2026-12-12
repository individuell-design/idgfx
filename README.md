# idgfx — glyphs as data

One package, one job: turn SVG glyph documents into the **payload** a browser
module paints. The files stay the authored source; the payload is the generated
artefact, exactly like a `.min.css` from its `.css`.

Two readers share the contract this document defines: **this package writes** the
payload, **`src/js/idmods/gfx.js` in the idkit repository reads** it. A project that
ships glyphs ships both the payload and the files.

```
core/*.svg          # the framework set: copy source for a project's own gfx/
gfx.go, path.go     # document -> Glyph, path data in the shortest spelling
split.go            # Glyph -> one payload line
core.go             # Core, Vendor, Compose, Subset, CopyFiles, Skip
LICENSE-lucide      # the notice of the set the documents come from
```

## Where the documents come from

The reference set is **[Lucide](https://lucide.dev/icons/)** — pick a glyph there
before drawing one:

- **Name = Lucide's name** (`arrow-down`, `folder-plus`, `external-link`): one
  word, lowercase, kebab for a compound. The registry is a name table, so a
  second spelling of the same icon is a second glyph.
- **Grid = Lucide's grid**: 24×24 viewBox, 2px stroke, round cap and join, no
  colour (`currentColor`). That is exactly the preset this package encodes
  against, so a Lucide file drops in unchanged and a hand-drawn one is measured
  on the same grid.
- **The set is Lucide's ISC licence**, plus MIT for the icons Lucide inherited
  from Feather. The notice ships verbatim in
  [`LICENSE-lucide`](LICENSE-lucide) — keep it with any copy of `core/`.
- A glyph Lucide does not have (`logo`, `spinner`, `panel`, `move-into`, …) is
  drawn to the same grid and follows the same naming rule. A project's own file
  wins over a core file of the same name, so a host can replace a framework
  glyph without renaming it — and it never needs a second icon set next to it.

## Using it in a project

A project owns the documents it paints. Materialise the set, review it, commit
it - then compose from that directory. The core is a **copy source**, not a
build base:

```sh
go run github.com/individuell-design/idgfx/cmd/vendor -dir src/gfx -all
```

```go
// build step of the project: the project's own directory, never the core
all, err := idgfx.Scan("src/gfx")                 // or ScanFS(any fs.FS)
used, err := idgfx.Subset(all, names)             // only what the pages name
payload, err := idgfx.Encode(used)                // -> gfx/panel.txt, gfx/cms.txt, ...
err = idgfx.CopyFiles(os.DirFS("src/gfx"), "dist/gfx")   // the documents, skipped ones too
```

- **The core is a copy source, not a build base.** `Compose(core, dir)` still
  exists for a project that deliberately wants the framework set at build time;
  it is not the default, and no first-party project composes it. A project that
  vendored its set paints exactly what it reviewed.
- **A project's own file wins** over a core file of the same name — that is how a
  host replaces a framework glyph without renaming it. A name the project adds is
  simply part of its set.
- `Vendor` refuses a name the core does not have: re-vendoring is an explicit
  act, and a typo must not leave a missing box.
- `Subset` refuses a name that does not exist: a payload must never silently lose
  what a page asks for.
- `CopyFiles` writes the skipped documents as well (`spinner`: its SMIL animation
  has to live inside the file), because a stylesheet may paint them as chrome.
- `idgfx.Skip(reason, names...)` extends the set `Scan` leaves out.

- **Only what `Scan`/`Compose` read can be painted.** A payload is a closed set: a name
  that the build did not read is `missing` in the browser, it never falls back to
  a file. That is what makes a host's own registry possible — and it is the reason
  a host that keeps glyph documents outside the composed directory must compose
  them too, not link them: a theme file that overrides a framework name
  (`embeds/gfx/play.svg`, served by a `/gfx/:name` file route) is a *different
  drawing* from the core one (measured: `play`, `link`, `trash`), so a trigger for
  that name paints the core shape unless the composition read the theme's file.
  `ScanLoose` exists for exactly that directory: it reads a gfx/ that also holds
  pictures (`logo`, `wordmark`), reports them, and leaves them as files.


## The documents (`core/*.svg` and a project's own)

One file per glyph, **no prefixes, no duplicates**, geometry only: `xmlns`,
`viewBox` and the shape attributes. No `id`, no `width`/`height`, no comments.

- **Keep** the paint at the **root** (`fill`, `stroke`, `stroke-width`, and
  `stroke-linecap`/`stroke-linejoin`, which are `round` in every glyph). A glyph
  whose shapes paint themselves still declares `fill="none" stroke="none"` at the
  root — the converter **fails a file with geometry but no paint**, because it
  cannot tell "unpainted" from "wants the preset".
- **Drop** the root `id` (no `<use>` fragment exists), `width`/`height` (the
  `viewBox` carries size *and* ratio), comments, attribute-less `<g>` wrappers.
- **Shapes**: `path`, `polyline`, `polygon`, `line`, `circle`, `ellipse`, `rect`
  (with `rx`/`ry`) convert. `circle` and `rect` become one token (`O`/`R`) instead
  of a path. A `<g>`, `<defs>`, `<animate>` or `<style>` does not — such a file is
  either rewritten or listed in `Skipped` (`spinner`).
- **Prefer `currentColor`** for paint: inside a page the glyph is real markup and
  inherits the text colour. The files a **stylesheet paints as an image** are the
  exception — form chrome (`chevron`, `search`, `tick`, `check`, `invalid`,
  `spinner`). They keep their colour inline as
  `style="stroke: var(--c-*, <fallback-hex>)"`, because an image document cannot
  inherit `currentColor`. The payload drops that root `style`: as markup the same
  glyph inherits `color`, and an inline `stroke` would win over the page.
- **Alpha is fine** (`opacity`), and it reaches the payload. Keep it sparing — a
  16px glyph has to read.
- **Merge** shapes with the same paint into one drawing; the converter groups them
  anyway (the three lines and three dots of a slider become two paths, one per
  paint), as long as the picture cannot tell — a shape that would move below a
  later group, or two fills that would cancel out in one path, stay separate.


## The payload

One line per glyph, names sorted:

| Element | Meaning |
|---|---|
| `name\|` | the name, `\|`, then the body |
| `~24 24` | `viewBox` without the leading `0 0 ` (preset `0 0 24 24`) |
| `{f=…;s=…;w=…;a=…;o=…}` | paint: `f` fill (`none`), `s` stroke (`currentColor`), `w` stroke-width (`2`), `a` stroke-dasharray, `o` opacity |
| `!` / `!colour:` | the common filled shape: `f=currentColor` / `f=<colour>`, both with `s=none` |
| `O cx cy r` | a circle, drawn as its two half arcs |
| `R x y w h r` | a rect, rounded with `r` (`0` = square corners), pill when the corners use a side up |
| path data | everything else, in the spelling the converter writes |

```
check|M20 6 9 17l-5-5
frame|{a=4 3.5}R3.5 3.5 17 17 2
sepia|{}O12 12 9{f=currentColor;s=none;o=.45}M12 3a9 9 0 000 18z
```

The preset is what a glyph inherits where neither the file nor the line says
otherwise: 24×24, fill `none`, stroke `currentColor` at `2px` with round ends.
`stroke-linecap`/`stroke-linejoin` are therefore **not** part of the payload, and a
`style=""` is not either (see the chrome files above).

Three rules make a line readable without separators:

- A paint element belongs to the shape that **follows** it; the *first* one is the
  glyph's. So a glyph with more than one shape always opens with its paint — `{}`
  when it says nothing — and a shape that follows another one starts with its own
  (`{}` when it inherits), or two path data strings would run into one.
- A glyph with exactly **one** shape carries that shape's paint at glyph level: the
  token would be read as the glyph's anyway, and this is what lets an attribute the
  markup sets (`fill`, `stroke-width`, `opacity`) win over it.
- An element starts with `~ { ! O R` — no byte of path data is one, which is why no
  separator is needed. There is no alias entry: two identical drawings would be one
  file, not two names.

**Numbers.** Every written number sits on the 1e-4 grid (`round4` in `path.go`) and
is spelled in its shortest exact form: no exponent, no trailing zeros, no leading
zero in path data (`.5` instead of `0.5`), and a negative zero is written `0`. The
grid drops the noise of the arithmetic behind a converted shape — `58.3 − 50.6` is
`7.699999999999996` in float64 and is written `7.7` — it never shortens a drawing:
a coordinate with up to four decimals is reproduced exactly. Above `|1e6|` the grid
is no longer exact, so such a value is a build error instead of a rounded one
(`limit`). The browser module mirrors the grid (`fmt`) when it expands an `O`/`R`
macro, so both sides write the same bytes.


## Versioning

The payload format is **v1**; the file name carries it (`gfx/glyphs.v1.txt`), so a
module of one generation never mis-reads the payload of another — it asks for its
own version, and a converter that changes the format writes a new name. `idgfx` and
the idkit module are released together; a project pins both.

## Checking a change

`go test ./...` is the contract probe: every core glyph must convert
(`TestSplitRoundTrip` re-reads the payload with a Go mirror of the module's parser
and compares the drawing segment by segment), the macros must expand to the drawing
they abbreviate (`TestSplitMacros`), and every rejection in `TestParseRejects` is a
file the converter refuses by design — never a silent drop.
