package idgfx

import (
	"math"
	"testing"
)

// sameGeometry reports two parsed paths that draw the same: command by command,
// every coordinate within one step of the 1e-4 grid.
func sameGeometry(a, b []seg) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].cmd != b[i].cmd {
			return false
		}
		for k := 0; k < argc[a[i].cmd]; k++ {
			if math.Abs(a[i].a[k]-b[i].a[k]) > 1e-4 {
				return false
			}
		}
	}
	return true
}

func mustPath(t *testing.T, d string) []seg {
	t.Helper()
	segs, err := parsePath(d)
	if err != nil {
		t.Fatalf("parsePath(%q): %v", d, err)
	}
	return segs
}

// format picks the shortest spelling; the cases are the ones the glyph set is
// made of, plus the number forms a minifier writes.
func TestPack(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"M4 7L20 7", "M4 7h16"},
		{"M20 6L9 17L4 12", "M20 6 9 17l-5-5"},
		{"M12 2L20 20L4 20Z", "M12 2l8 18H4z"},
		{"M9 12A3 3 0 1 0 15 12A3 3 0 1 0 9 12Z", "M9 12a3 3 0 106 0 3 3 0 10-6 0z"},
		{"M11.1 17A0.9 0.9 0 1 0 12.9 17", "M11.1 17a.9.9 0 101.8 0"},
		{"M3 6h18 M8 6V4", "M3 6h18M8 6V4"},
		{"M12 4v15 M19 12l-7 7-7-7", "M12 4v15m7-7-7 7-7-7"},
		{"M0 0C1 1 2 2 3 3S5 5 6 6", "M0 0c1 1 2 2 3 3s2 2 3 3"},
		// An initial m is absolute; the pairs behind it are relative linetos.
		{"m21 2-9.6 9.6", "M21 2l-9.6 9.6"},
		{"m.5.5 3 3", "M.5.5l3 3"},
		{"M1e1 1E0l-1e-1 0", "M10 1h-.1"},
		{"M 1,2 , 3,4", "M1 2l2 2"},
		// A zero-length line is a dot under round caps: it has to stay.
		{"M5 5L5 5", "M5 5l0 0"},
		{"M-0 5h-0.00001", "M0 5l0 0"},
	} {
		got, err := pack(tc.in)
		if err != nil {
			t.Errorf("pack(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("pack(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if !sameGeometry(mustPath(t, tc.in), mustPath(t, got)) {
			t.Errorf("pack(%q) = %q draws something else", tc.in, got)
		}
		if again, _ := pack(got); again != got {
			t.Errorf("pack is not stable: %q -> %q", got, again)
		}
	}
}

func TestParsePathRejects(t *testing.T) {
	for _, d := range []string{
		"", "  ", "garbage", "L1 1", "M1", "M1 1 2", "M0 0X1 1", "M0 0Z5",
		"M0 0A1 1 0 2 0 1 1", "MNaN 0", "MInf 0", "M1e9 0", "M0 0h", "M0 0h0x10",
	} {
		if segs, err := parsePath(d); err == nil {
			t.Errorf("parsePath(%q) = %v, want an error", d, segs)
		}
	}
}

// The box may be too large, never too small - and for the shapes the set is
// made of (circles, straight lines) it is exact, or merge would refuse to join
// neighbours that do not touch.
func TestBounds(t *testing.T) {
	for _, tc := range []struct {
		d    string
		want box
	}{
		{"M9 12A3 3 0 1 0 15 12A3 3 0 1 0 9 12Z", box{9, 9, 15, 15}},
		{"M4 7L20 7", box{4, 7, 20, 7}},
		{"M5 4H19A2 2 0 0 1 21 6V18A2 2 0 0 1 19 20H5A2 2 0 0 1 3 18V6A2 2 0 0 1 5 4Z", box{3, 4, 21, 20}},
		{"M0 0C0 10 10 10 10 0", box{0, 0, 10, 10}},
		{"M0 0Q5 10 10 0T20 0", box{0, -10, 20, 10}},
	} {
		got := bounds(mustPath(t, tc.d))
		for i, pair := range [][2]float64{{got.x0, tc.want.x0}, {got.y0, tc.want.y0}, {got.x1, tc.want.x1}, {got.y1, tc.want.y1}} {
			if math.Abs(pair[0]-pair[1]) > 1e-9 {
				t.Errorf("bounds(%q) = %v, want %v (side %d)", tc.d, got, tc.want, i)
				break
			}
		}
	}
}

func TestNum(t *testing.T) {
	for _, tc := range []struct {
		v           float64
		num, short_ string
	}{
		{58.3 - 50.6, "7.7", "7.7"},
		{-0.00001, "0", "0"},
		{0.9, "0.9", ".9"},
		{-0.45, "-0.45", "-.45"},
		{12, "12", "12"},
	} {
		if got := num(tc.v); got != tc.num {
			t.Errorf("num(%v) = %q, want %q", tc.v, got, tc.num)
		}
		if got := short(tc.v); got != tc.short_ {
			t.Errorf("short(%v) = %q, want %q", tc.v, got, tc.short_)
		}
	}
}

// Whatever parses must come back as the same drawing, in data that parses
// again. Run with: go test -fuzz=FuzzPack ./internal/gfx
func FuzzPack(f *testing.F) {
	for _, seed := range []string{
		"M4 7L20 7", "m.5.5 3 3", "M9 12A3 3 0 1 0 15 12A3 3 0 1 0 9 12Z",
		"M43 80.4h4.8v4.8H43zm-19.6 48.1h5", "M0 0C1 1 2 2 3 3S5 5 6 6Q1 1 2 2T3 3",
		"M1e1-1E0l-1e-1.5.5", "M17 3a2.828 2.828 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5L17 3z",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, d string) {
		segs, err := parsePath(d)
		if err != nil {
			return
		}
		out := format(segs)
		back, err := parsePath(out)
		if err != nil {
			t.Fatalf("format(%q) = %q does not parse: %v", d, out, err)
		}
		if !sameGeometry(segs, back) {
			t.Fatalf("format(%q) = %q draws something else", d, out)
		}
	})
}
