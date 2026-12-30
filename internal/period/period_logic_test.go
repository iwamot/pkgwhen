package period

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for _, tt := range []struct {
		text string
		want time.Duration
	}{
		{"36h", 36 * time.Hour},
		{"1d", 24 * time.Hour},
		{"2w", 14 * 24 * time.Hour},
		{"0d", 0},
		{"007h", 7 * time.Hour},
		// The longest a duration can be.
		{"2562047h", 2562047 * time.Hour},
		{"106751d", 106751 * 24 * time.Hour},
		{"15250w", 15250 * 7 * 24 * time.Hour},
	} {
		if got, err := Parse(tt.text); err != nil || got != tt.want {
			t.Errorf("Parse(%q) = %v, %v; want %v", tt.text, got, err, tt.want)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		// No count or no unit.
		{"", `"": want a count and a unit, such as 36h, 1d, or 2w`},
		{"1", `"1": want a count and a unit, such as 36h, 1d, or 2w`},
		{"d", `"d": want a count and a unit, such as 36h, 1d, or 2w`},
		{"15", `"15": unknown unit "5"; use h, d, or w`},
		// Not a count.
		{"-1d", `"-1d": want a count and a unit, such as 36h, 1d, or 2w`},
		{"+1d", `"+1d": want a count and a unit, such as 36h, 1d, or 2w`},
		{"1.5h", `"1.5h": want a count and a unit, such as 36h, 1d, or 2w`},
		{"1e3h", `"1e3h": want a count and a unit, such as 36h, 1d, or 2w`},
		{"0x1h", `"0x1h": want a count and a unit, such as 36h, 1d, or 2w`},
		{"1_0h", `"1_0h": want a count and a unit, such as 36h, 1d, or 2w`},
		{" 1d", `" 1d": want a count and a unit, such as 36h, 1d, or 2w`},
		{"1 d", `"1 d": want a count and a unit, such as 36h, 1d, or 2w`},
		{"1d12h", `"1d12h": want a count and a unit, such as 36h, 1d, or 2w`},
		{"１d", `"１d": want a count and a unit, such as 36h, 1d, or 2w`},
		// Longer than a duration can be.
		{"2562048h", `"2562048h": want a count and a unit, such as 36h, 1d, or 2w`},
		{"106752d", `"106752d": want a count and a unit, such as 36h, 1d, or 2w`},
		{"15251w", `"15251w": want a count and a unit, such as 36h, 1d, or 2w`},
		{"99999999999999999999h", `"99999999999999999999h": want a count and a unit, such as 36h, 1d, or 2w`},
		// Not a unit.
		{"1m", `"1m": m could mean minutes or months; use h, d, or w`},
		{"xm", `"xm": m could mean minutes or months; use h, d, or w`},
		{"30s", `"30s": unknown unit "s"; use h, d, or w`},
		{"1y", `"1y": unknown unit "y"; use h, d, or w`},
		{"1D", `"1D": unknown unit "D"; use h, d, or w`},
		{"1d ", `"1d ": unknown unit " "; use h, d, or w`},
		{"1日", `"1日": unknown unit "日"; use h, d, or w`},
		{"1\xff", `"1\xff": unknown unit "\xff"; use h, d, or w`},
	} {
		if got, err := Parse(tt.text); got != 0 || err == nil || err.Error() != tt.want {
			t.Errorf("Parse(%q) = %v, %v; want %q", tt.text, got, err, tt.want)
		}
	}
}
