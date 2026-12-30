package release

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

const day = 24 * time.Hour

var (
	now = time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)

	hourOld   = Release{Version: "3.0.0", Published: time.Date(2026, 9, 6, 11, 0, 0, 0, time.UTC)}
	dayOld    = Release{Version: "2.0.0", Published: time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)}
	monthOld  = Release{Version: "1.0.0", Published: time.Date(2026, 8, 7, 12, 0, 0, 0, time.UTC)}
	hourPre   = Release{Version: "3.1.0rc1", Published: time.Date(2026, 9, 6, 11, 0, 0, 0, time.UTC), Prerelease: true}
	dayYanked = Release{Version: "2.1.0", Published: time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC), Yanked: true}
	monthGone = Release{Version: "0.9.0", Published: time.Date(2026, 8, 7, 12, 0, 0, 0, time.UTC), Deprecated: true}
	future    = Release{Version: "4.0.0", Published: time.Date(2026, 9, 6, 12, 0, 0, 1, time.UTC)}
	// Published on September 5 in UTC, though not in Japan.
	fromJapan = Release{Version: "1.2.3", Published: time.Date(2026, 9, 6, 8, 59, 59, 999999999, time.FixedZone("", 9*60*60))}

	noWindow   = Window{}
	atLeastDay = Window{MinAge: day, MinAgeSet: true, MinAgeText: "24h"}
	lastDay    = Window{Since: day, SinceSet: true, SinceText: "1d"}
	dayToMonth = Window{MinAge: day, MinAgeSet: true, MinAgeText: "1d", Since: 30 * day, SinceSet: true, SinceText: "30d"}
)

func TestMarks(t *testing.T) {
	for _, tt := range []struct {
		release Release
		want    []string
	}{
		{Release{Version: "1.0"}, nil},
		{Release{Yanked: true}, []string{"yanked"}},
		{Release{Deprecated: true}, []string{"deprecated"}},
		{Release{Prerelease: true}, []string{"pre"}},
		{Release{Yanked: true, Prerelease: true}, []string{"yanked", "pre"}},
		{Release{Prerelease: true, Deprecated: true, Yanked: true}, []string{"yanked", "deprecated", "pre"}},
	} {
		if got := tt.release.Marks(); !slices.Equal(got, tt.want) {
			t.Errorf("%+v.Marks() = %q, want %q", tt.release, got, tt.want)
		}
	}
}

// Both edges belong to the window.
func TestKeep(t *testing.T) {
	for _, tt := range []struct {
		window  Window
		release Release
		now     time.Time
		want    bool
	}{
		{noWindow, monthOld, now, true},
		{noWindow, future, now, true},
		{atLeastDay, dayOld, now, true},
		{atLeastDay, Release{Published: time.Date(2026, 9, 5, 12, 0, 0, 1, time.UTC)}, now, false},
		{atLeastDay, monthOld, now, true},
		{atLeastDay, future, now, false},
		{lastDay, dayOld, now, true},
		{lastDay, Release{Published: time.Date(2026, 9, 5, 11, 59, 59, 999999999, time.UTC)}, now, false},
		{lastDay, hourOld, now, true},
		{lastDay, future, now, true},
		{dayToMonth, hourOld, now, false},
		{dayToMonth, dayOld, now, true},
		{dayToMonth, monthOld, now, true},
		{dayToMonth, Release{Published: time.Date(2026, 8, 7, 11, 59, 59, 0, time.UTC)}, now, false},
		// A length of zero is one all the same.
		{Window{MinAgeSet: true}, future, now, false},
		{Window{SinceSet: true}, hourOld, now, false},
		{Window{MinAge: day, Since: time.Minute}, hourOld, now, true},
	} {
		if got := tt.window.Keep(tt.release, tt.now); got != tt.want {
			t.Errorf("%+v.Keep(%v) = %v, want %v", tt.window, tt.release, got, tt.want)
		}
	}
}

func TestFilter(t *testing.T) {
	for _, tt := range []struct {
		releases []Release
		now      time.Time
		window   Window
		want     []Release
	}{
		{nil, now, noWindow, nil},
		{[]Release{monthOld, hourOld, dayOld}, now, noWindow, []Release{monthOld, hourOld, dayOld}},
		{[]Release{monthOld, hourOld, dayOld}, now, atLeastDay, []Release{monthOld, dayOld}},
		{[]Release{monthOld, hourOld, dayOld}, now, lastDay, []Release{hourOld, dayOld}},
		{[]Release{hourOld}, now, dayToMonth, nil},
	} {
		if got := Filter(tt.releases, tt.now, tt.window); !slices.Equal(got, tt.want) {
			t.Errorf("Filter(%v, %+v) = %v, want %v", tt.releases, tt.window, got, tt.want)
		}
	}
}

func TestUnmarked(t *testing.T) {
	for _, tt := range []struct{ releases, want []Release }{
		{nil, nil},
		{[]Release{hourPre, monthOld, dayYanked, hourOld, monthGone}, []Release{monthOld, hourOld}},
		{[]Release{hourPre, dayYanked, monthGone}, nil},
	} {
		if got := Unmarked(tt.releases); !slices.Equal(got, tt.want) {
			t.Errorf("Unmarked(%v) = %v, want %v", tt.releases, got, tt.want)
		}
	}
}

func TestUnmarkedNote(t *testing.T) {
	for _, tt := range []struct {
		releases []Release
		now      time.Time
		want     string
	}{
		{nil, now, ""},
		{[]Release{hourPre, monthOld}, now, ""},
		{[]Release{monthGone, dayYanked}, now, "every version left is marked; newest is 2.1.0 (yanked), published 1d ago; drop --unmarked to see them"},
		{[]Release{hourPre, dayYanked}, now, "every version left is marked; newest is 3.1.0rc1 (pre), published 1h ago; drop --unmarked to see them"},
	} {
		if got := UnmarkedNote(tt.releases, tt.now); got != tt.want {
			t.Errorf("UnmarkedNote(%v) = %q, want %q", tt.releases, got, tt.want)
		}
	}
}

func TestNote(t *testing.T) {
	for _, tt := range []struct {
		releases []Release
		now      time.Time
		window   Window
		want     string
	}{
		// The window did not empty these.
		{nil, now, dayToMonth, ""},
		{[]Release{monthOld, hourOld}, now, noWindow, ""},
		{[]Release{monthOld, hourOld}, now, atLeastDay, ""},
		{[]Release{monthOld, hourOld}, now, lastDay, ""},
		// Too new, which can be waited out.
		{[]Release{hourPre, future}, now, atLeastDay, "no version is older than 24h; newest is 4.0.0, published 0s ago"},
		// Too old.
		{[]Release{monthGone, {Version: "0.1", Published: time.Date(2025, 3, 5, 12, 0, 0, 0, time.UTC)}}, now, lastDay, "no version published in the last 1d; latest is 0.9.0 (deprecated), published 30d ago"},
		// Between two versions, or past them all.
		{[]Release{{Version: "0.1", Published: time.Date(2025, 3, 5, 12, 0, 0, 0, time.UTC)}, hourOld}, now, dayToMonth, "no version published in the last 30d is older than 1d; newest is 3.0.0, published 1h ago"},
		{[]Release{{Version: "0.1", Published: time.Date(2025, 3, 5, 12, 0, 0, 0, time.UTC)}}, now, dayToMonth, "no version published in the last 30d; latest is 0.1, published 550d ago"},
	} {
		if got := Note(tt.releases, tt.now, tt.window); got != tt.want {
			t.Errorf("Note(%v, %+v) = %q, want %q", tt.releases, tt.window, got, tt.want)
		}
	}
}

func TestNoVersions(t *testing.T) {
	for _, tt := range []struct{ registry, want string }{
		{"github-releases", "no releases published (the repository may have tags but no releases)"},
		{"pypi", "no versions with a publish date"},
		{"npm", "no versions with a publish date"},
	} {
		if got := NoVersions(tt.registry); got != tt.want {
			t.Errorf("NoVersions(%q) = %q, want %q", tt.registry, got, tt.want)
		}
	}
}

func TestSorted(t *testing.T) {
	for _, tt := range []struct{ releases, want []Release }{
		{nil, nil},
		{[]Release{dayOld, monthOld, hourOld}, []Release{hourOld, dayOld, monthOld}},
		// Of one instant, whatever the zone, by the text, so 1.9 is before 1.10.
		{
			[]Release{{Version: "1.1"}, {Version: "1.10"}, dayOld, {Version: "v1"}, {Version: "1.9"}},
			[]Release{dayOld, {Version: "v1"}, {Version: "1.9"}, {Version: "1.10"}, {Version: "1.1"}},
		},
		{
			[]Release{{Version: "a", Published: time.Date(2026, 9, 5, 23, 59, 59, 999999999, time.UTC)}, fromJapan},
			[]Release{{Version: "a", Published: time.Date(2026, 9, 5, 23, 59, 59, 999999999, time.UTC)}, fromJapan},
		},
	} {
		if got := Sorted(tt.releases); !slices.Equal(got, tt.want) {
			t.Errorf("Sorted(%v) = %v, want %v", tt.releases, got, tt.want)
		}
	}
}

func TestLimit(t *testing.T) {
	for _, tt := range []struct {
		releases []Release
		n        int
		want     []Release
		more     int
	}{
		{[]Release{hourOld, dayOld, monthOld}, 0, []Release{hourOld, dayOld, monthOld}, 0},
		{[]Release{hourOld, dayOld, monthOld}, 1, []Release{hourOld}, 2},
		{[]Release{hourOld, dayOld, monthOld}, 2, []Release{hourOld, dayOld}, 1},
		{[]Release{hourOld, dayOld, monthOld}, 3, []Release{hourOld, dayOld, monthOld}, 0},
		{[]Release{hourOld, dayOld, monthOld}, 20, []Release{hourOld, dayOld, monthOld}, 0},
		{[]Release{hourOld}, -1, []Release{hourOld}, 0},
		{nil, 1, nil, 0},
	} {
		if got, more := Limit(tt.releases, tt.n); more != tt.more || !slices.Equal(got, tt.want) {
			t.Errorf("Limit(%v, %d) = %v, %d; want %v, %d", tt.releases, tt.n, got, more, tt.want, tt.more)
		}
	}
}

func TestAge(t *testing.T) {
	for _, tt := range []struct {
		now, published time.Time
		want           string
	}{
		{now, now, "0s"},
		{now, time.Date(2026, 9, 6, 11, 59, 59, 1, time.UTC), "0s"},
		{now, time.Date(2026, 9, 6, 11, 59, 59, 0, time.UTC), "1s"},
		{now, time.Date(2026, 9, 6, 11, 59, 0, 1, time.UTC), "59s"},
		{now, time.Date(2026, 9, 6, 11, 59, 0, 0, time.UTC), "1m"},
		{now, time.Date(2026, 9, 6, 11, 0, 0, 1, time.UTC), "59m"},
		{now, time.Date(2026, 9, 6, 11, 0, 0, 0, time.UTC), "1h"},
		{now, time.Date(2026, 9, 5, 12, 0, 0, 1, time.UTC), "23h"},
		{now, time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC), "1d"},
		{now, time.Date(2026, 9, 4, 12, 0, 0, 1, time.UTC), "1d"},
		{now, time.Date(2025, 3, 4, 7, 0, 0, 0, time.UTC), "551d"},
		{now, time.Date(2026, 9, 6, 20, 0, 0, 0, time.FixedZone("", 9*60*60)), "1h"},
		// Not published yet, and longer ago than a duration can be.
		{now, time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC), "0s"},
		{now, time.Time{}, "106751d"},
	} {
		if got := Age(tt.now, tt.published); got != tt.want {
			t.Errorf("Age(%v, %v) = %q, want %q", tt.now, tt.published, got, tt.want)
		}
	}
}

func TestFind(t *testing.T) {
	for _, tt := range []struct {
		releases []Release
		version  string
		want     Release
		ok       bool
	}{
		{[]Release{{Version: "v1.0.0"}, monthOld, dayOld}, "1.0.0", monthOld, true},
		{[]Release{{Version: "v1.0.0"}, monthOld, dayOld}, "v1.0.0", Release{Version: "v1.0.0"}, true},
		{[]Release{monthOld, {Version: "1.0.0"}}, "1.0.0", monthOld, true},
		{[]Release{monthOld, dayOld}, "1.0", Release{}, false},
		{[]Release{monthOld, dayOld}, "V1.0.0", Release{}, false},
		{[]Release{monthOld, dayOld}, "", Release{}, false},
		{nil, "1.0.0", Release{}, false},
	} {
		if got, ok := Find(tt.releases, tt.version); got != tt.want || ok != tt.ok {
			t.Errorf("Find(%v, %q) = %v, %v; want %v, %v", tt.releases, tt.version, got, ok, tt.want, tt.ok)
		}
	}
}

func TestLatest(t *testing.T) {
	for _, tt := range []struct {
		releases []Release
		want     Release
		ok       bool
	}{
		{nil, Release{}, false},
		{[]Release{{}}, Release{}, true},
		{[]Release{dayOld, hourPre, monthOld}, hourPre, true},
		// The first of two published together.
		{[]Release{dayOld, dayYanked}, dayOld, true},
	} {
		if got, ok := Latest(tt.releases); got != tt.want || ok != tt.ok {
			t.Errorf("Latest(%v) = %v, %v; want %v, %v", tt.releases, got, ok, tt.want, tt.ok)
		}
	}
}

func TestDescribe(t *testing.T) {
	for _, tt := range []struct {
		release Release
		now     time.Time
		want    string
	}{
		{dayOld, now, "2.0.0, published 1d ago"},
		{hourPre, now, "3.1.0rc1 (pre), published 1h ago"},
		{Release{Version: "100%s", Published: now, Yanked: true, Deprecated: true}, now, "100%s (yanked, deprecated), published 0s ago"},
	} {
		if got := Describe(tt.release, tt.now); got != tt.want {
			t.Errorf("Describe(%+v) = %q, want %q", tt.release, got, tt.want)
		}
	}
}

func TestTable(t *testing.T) {
	for _, tt := range []struct {
		releases []Release
		now      time.Time
		want     string
	}{
		{nil, now, "VERSION  PUBLISHED  AGE\n"},
		{
			[]Release{hourPre, dayOld, {Version: "0.1", Published: time.Date(2025, 3, 5, 12, 0, 0, 0, time.UTC), Yanked: true, Deprecated: true}},
			now,
			"VERSION   PUBLISHED   AGE\n" +
				"3.1.0rc1  2026-09-06  1h    pre\n" +
				"2.0.0     2026-09-05  1d\n" +
				"0.1       2025-03-05  550d  yanked deprecated\n",
		},
	} {
		if got := Table(tt.releases, tt.now); got != tt.want {
			t.Errorf("Table(%v) =\n%s\nwant\n%s", tt.releases, got, tt.want)
		}
	}
}

func TestTables(t *testing.T) {
	for _, tt := range []struct {
		listings []Listing
		now      time.Time
		want     string
	}{
		{nil, now, "PACKAGE  VERSION  PUBLISHED  AGE\n"},
		// In the order given, and no row for one with nothing to list.
		{
			[]Listing{{"pypi", "six", []Release{hourPre, dayOld}, 3}, {"github-releases", "o/r", nil, 0}, {"npm", "@types/node", []Release{monthGone}, 0}},
			now,
			"PACKAGE          VERSION   PUBLISHED   AGE\n" +
				"pypi:six         3.1.0rc1  2026-09-06  1h   pre\n" +
				"pypi:six         2.0.0     2026-09-05  1d\n" +
				"npm:@types/node  0.9.0     2026-08-07  30d  deprecated\n",
		},
	} {
		if got := Tables(tt.listings, tt.now); got != tt.want {
			t.Errorf("Tables(%v) =\n%s\nwant\n%s", tt.listings, got, tt.want)
		}
	}
}

func TestCells(t *testing.T) {
	for _, tt := range []struct {
		release Release
		now     time.Time
		want    []string
	}{
		{dayOld, now, []string{"2.0.0", "2026-09-05", "1d", ""}},
		{Release{Version: "2", Published: now, Yanked: true, Prerelease: true}, now, []string{"2", "2026-09-06", "0s", "yanked pre"}},
		// The day is the one in UTC.
		{fromJapan, now, []string{"1.2.3", "2026-09-05", "12h", ""}},
	} {
		if got := cells(tt.release, tt.now); !slices.Equal(got, tt.want) {
			t.Errorf("cells(%+v) = %q, want %q", tt.release, got, tt.want)
		}
	}
}

func TestAlign(t *testing.T) {
	for _, tt := range []struct {
		rows [][]string
		want string
	}{
		{nil, ""},
		{[][]string{nil}, "\n"},
		{[][]string{{"VERSION", "AGE", ""}, {"1.10", "550d", "pre"}, {"1.9", "3h", ""}}, "VERSION  AGE\n1.10     550d  pre\n1.9      3h\n"},
		// Rows of different lengths, and cells with nothing in them.
		{[][]string{{"a"}, {"bbb", "c"}, nil, {"", "dd", "e"}}, "a\nbbb  c\n\n     dd  e\n"},
		{[][]string{{"é", "x"}, {"ab", "y"}}, "é   x\nab  y\n"},
	} {
		if got := align(tt.rows); got != tt.want {
			t.Errorf("align(%q) = %q, want %q", tt.rows, got, tt.want)
		}
	}
}

func TestWidths(t *testing.T) {
	for _, tt := range []struct {
		rows [][]string
		want []int
	}{
		{nil, nil},
		{[][]string{nil, {}}, nil},
		{[][]string{{"a", ""}, {"bbb"}, {"cc", "", "1234"}}, []int{3, 0, 4}},
	} {
		if got := widths(tt.rows); !slices.Equal(got, tt.want) {
			t.Errorf("widths(%q) = %v, want %v", tt.rows, got, tt.want)
		}
	}
}

func TestLine(t *testing.T) {
	for _, tt := range []struct {
		release Release
		now     time.Time
		want    string
	}{
		{dayOld, now, "2.0.0  2026-09-05T12:00:00Z  1d\n"},
		{Release{Version: "0.1", Published: hourOld.Published, Yanked: true, Prerelease: true}, now, "0.1  2026-09-06T11:00:00Z  1h  yanked pre\n"},
		{fromJapan, now, "1.2.3  2026-09-05T23:59:59Z  12h\n"},
	} {
		if got := Line(tt.release, tt.now); got != tt.want {
			t.Errorf("Line(%+v) = %q, want %q", tt.release, got, tt.want)
		}
	}
}

func TestMore(t *testing.T) {
	for _, tt := range []struct {
		n    int
		want string
	}{
		{1, "1 more version; pass -n N or --all to see it"},
		{2, "2 more versions; pass -n N or --all to see them"},
		{2356, "2356 more versions; pass -n N or --all to see them"},
	} {
		if got := More(tt.n); got != tt.want {
			t.Errorf("More(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestMoreOfSeveral(t *testing.T) {
	for _, tt := range []struct {
		packages int
		want     string
	}{
		{1, "1 package has more versions; pass -n N or --all to see them"},
		{3, "3 packages have more versions; pass -n N or --all to see them"},
	} {
		if got := MoreOfSeveral(tt.packages); got != tt.want {
			t.Errorf("MoreOfSeveral(%d) = %q, want %q", tt.packages, got, tt.want)
		}
	}
}

func TestJSON(t *testing.T) {
	for _, tt := range []struct {
		registry, name string
		releases       []Release
		more           int
		now            time.Time
		want           string
	}{
		{"npm", "@types/node", nil, 0, now, `{
  "registry": "npm",
  "name": "@types/node",
  "versions": [],
  "more": 0
}
`},
		{"pypi", "openai-agents", []Release{hourPre, dayYanked}, 118, now, `{
  "registry": "pypi",
  "name": "openai-agents",
  "versions": [
    {
      "version": "3.1.0rc1",
      "published": "2026-09-06T11:00:00Z",
      "age_seconds": 3600,
      "yanked": false,
      "deprecated": false,
      "prerelease": true
    },
    {
      "version": "2.1.0",
      "published": "2026-09-05T12:00:00Z",
      "age_seconds": 86400,
      "yanked": true,
      "deprecated": false,
      "prerelease": false
    }
  ],
  "more": 118
}
`},
	} {
		if got := JSON(tt.registry, tt.name, tt.releases, tt.more, tt.now); got != tt.want {
			t.Errorf("JSON(%q, %q, %v, %d) = %s, want %s", tt.registry, tt.name, tt.releases, tt.more, got, tt.want)
		}
	}
}

func TestJSONs(t *testing.T) {
	for _, tt := range []struct {
		listings []Listing
		now      time.Time
		want     string
	}{
		{nil, now, "{\n  \"packages\": []\n}\n"},
		{[]Listing{{"npm", "a", []Release{monthGone}, 2}, {"github-releases", "o/r", nil, 0}}, now, `{
  "packages": [
    {
      "registry": "npm",
      "name": "a",
      "versions": [
        {
          "version": "0.9.0",
          "published": "2026-08-07T12:00:00Z",
          "age_seconds": 2592000,
          "yanked": false,
          "deprecated": true,
          "prerelease": false
        }
      ],
      "more": 2
    },
    {
      "registry": "github-releases",
      "name": "o/r",
      "versions": [],
      "more": 0
    }
  ]
}
`},
	} {
		if got := JSONs(tt.listings, tt.now); got != tt.want {
			t.Errorf("JSONs(%v) = %s, want %s", tt.listings, got, tt.want)
		}
	}
}

func TestDocumentOf(t *testing.T) {
	for _, tt := range []struct {
		listing Listing
		now     time.Time
		want    document
	}{
		{Listing{Registry: "npm", Name: "a"}, now, document{Registry: "npm", Name: "a", Versions: []entry{}}},
		// To the whole second in UTC, and never an age below zero.
		{
			Listing{"github-releases", "o/r", []Release{future, fromJapan, {Version: "1", Published: hourOld.Published, Yanked: true, Deprecated: true, Prerelease: true}}, 7}, now,
			document{"github-releases", "o/r", []entry{
				{Version: "4.0.0", Published: "2026-09-06T12:00:00Z"},
				{Version: "1.2.3", Published: "2026-09-05T23:59:59Z", AgeSeconds: 43200},
				{"1", "2026-09-06T11:00:00Z", 3600, true, true, true},
			}, 7},
		},
	} {
		if got := documentOf(tt.listing, tt.now); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("documentOf(%+v) = %+v, want %+v", tt.listing, got, tt.want)
		}
	}
}

func TestIndented(t *testing.T) {
	for _, tt := range []struct {
		doc  any
		want string
	}{
		{map[string][]document{"packages": {}}, "{\n  \"packages\": []\n}\n"},
		{document{Registry: "npm", Name: "a\"b\\c\n<é>", Versions: []entry{}, More: 1}, `{
  "registry": "npm",
  "name": "a\"b\\c\n\u003cé\u003e",
  "versions": [],
  "more": 1
}
`},
	} {
		if got := indented(tt.doc); got != tt.want {
			t.Errorf("indented(%+v) = %s, want %s", tt.doc, got, tt.want)
		}
	}
}
