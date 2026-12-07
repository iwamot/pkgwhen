package period

import (
	"math"
	"math/big"
	"strings"
	"testing"
	"time"
)

// Counts written every way a count might be: around the largest each unit
// takes, past what an int64 holds, signed, fractional, padded, empty.
var counts = []string{
	"0", "1", "01", "36", "106751", "106752", "15250", "15251", "2562047", "2562048",
	"9223372036854775807", "99999999999999999999",
	"-1", "+1", "-0", "1.5", "1e3", " 1", "1 ", "1_0", "0x1", "",
}

var units = map[string]time.Duration{"h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour}

// count reads a count as ASCII digits alone, or reports that it is not one.
func count(s string) (*big.Int, bool) {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return nil, false
	}
	n, _ := new(big.Int).SetString(s, 10)
	return n, true
}

func TestParseReadsACountOfHoursDaysOrWeeks(t *testing.T) {
	for _, c := range counts {
		for _, unit := range []string{"h", "d", "w", "m", "s", "H", "D"} {
			s := c + unit
			got, err := Parse(s)
			per, known := units[unit]
			n, isCount := count(c)
			var want string
			switch {
			case len(s) < 2:
				want = "want a count"
			case unit == "m":
				want = "minutes or months"
			case !known:
				want = `unknown unit "` + unit + `"`
			case !isCount:
				want = "want a count"
			default:
				total := new(big.Int).Mul(n, big.NewInt(int64(per)))
				if total.Cmp(big.NewInt(math.MaxInt64)) > 0 {
					want = "want a count"
					break
				}
				if err != nil || got != time.Duration(total.Int64()) {
					t.Errorf("Parse(%q) = %v, %v; want %v", s, got, err, time.Duration(total.Int64()))
				}
				continue
			}
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("Parse(%q) = %v, %v; want an error containing %q", s, got, err, want)
			}
		}
	}
	// Too short to hold a count and a unit.
	for _, s := range []string{"", "1", "d"} {
		if _, err := Parse(s); err == nil || !strings.Contains(err.Error(), "want a count") {
			t.Errorf("Parse(%q) err = %v", s, err)
		}
	}
}
