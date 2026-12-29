package release

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var now = time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) time.Time { return now.Add(-d) }

// marked is every combination of marks, with how they are listed.
var marked = []struct {
	r     Release
	marks []string
}{
	{Release{}, nil},
	{Release{Yanked: true}, []string{"yanked"}},
	{Release{Deprecated: true}, []string{"deprecated"}},
	{Release{Prerelease: true}, []string{"pre"}},
	{Release{Yanked: true, Deprecated: true}, []string{"yanked", "deprecated"}},
	{Release{Yanked: true, Prerelease: true}, []string{"yanked", "pre"}},
	{Release{Deprecated: true, Prerelease: true}, []string{"deprecated", "pre"}},
	{Release{Yanked: true, Deprecated: true, Prerelease: true}, []string{"yanked", "deprecated", "pre"}},
}

func TestMarksOfEveryCombination(t *testing.T) {
	for _, m := range marked {
		if got := m.r.Marks(); !slices.Equal(got, m.marks) {
			t.Errorf("Marks(%+v) = %v, want %v", m.r, got, m.marks)
		}
	}
}

// ages are durations around every place the unit changes, whole and not, and
// in the future, with how they are written.
var ages = []struct {
	d    time.Duration
	text string
}{
	{-time.Hour, "0s"}, {-time.Nanosecond, "0s"}, {0, "0s"}, {time.Millisecond, "0s"}, {time.Second - 1, "0s"},
	{time.Second, "1s"}, {30 * time.Second, "30s"}, {time.Minute - 1, "59s"},
	{time.Minute, "1m"}, {90 * time.Second, "1m"}, {59 * time.Minute, "59m"}, {time.Hour - time.Second, "59m"},
	{time.Hour, "1h"}, {2*time.Hour - 1, "1h"}, {3 * time.Hour, "3h"}, {23*time.Hour + 59*time.Minute, "23h"},
	{day, "1d"}, {2*day - 1, "1d"}, {3 * day, "3d"}, {45 * day, "45d"}, {551*day + 5*time.Hour, "551d"},
}

// An age is a whole count of the largest unit it holds one of, and what the
// count leaves out is less than one more. The future has no age.
func TestAgeCountsTheLargestUnitThatFits(t *testing.T) {
	for _, a := range ages {
		d := a.d
		got := Age(now, at(d))
		if got != a.text {
			t.Errorf("Age(%v ago) = %q, want %q", d, got, a.text)
		}
		count, err := strconv.Atoi(got[:len(got)-1])
		unit := map[byte]time.Duration{'d': day, 'h': time.Hour, 'm': time.Minute, 's': time.Second}[got[len(got)-1]]
		if err != nil || unit == 0 {
			t.Fatalf("Age(%v ago) = %q", d, got)
		}
		past := max(d, 0)
		if n := time.Duration(count); n*unit > past || past >= (n+1)*unit {
			t.Errorf("Age(%v ago) = %q", d, got)
		}
		for _, larger := range []time.Duration{day, time.Hour, time.Minute} {
			if larger > unit && past >= larger {
				t.Errorf("Age(%v ago) = %q, with a larger unit that fits", d, got)
			}
		}
	}
}

// Find gives the release spelled exactly as asked, the first if several are,
// and nothing for another spelling.
func TestFindMatchesTheExactSpelling(t *testing.T) {
	versions := []string{"1.0.0", "v1.1.0", "1.1.0", "V1.1.0", ""}
	for size := range len(versions) + 1 {
		var rs []Release
		for i, v := range append(slices.Clone(versions[:size]), versions[:size]...) {
			rs = append(rs, Release{Version: v, Published: at(time.Duration(i) * day)})
		}
		for i, v := range append(slices.Clone(versions), "1.0", " 1.0.0") {
			got, ok := Find(rs, v)
			if ok != (i < size) {
				t.Errorf("Find(%v, %q) = %v, %v", rs, v, got, ok)
			}
			if ok && got != rs[i] || !ok && got != (Release{}) {
				t.Errorf("Find(%v, %q) = %v, %v", rs, v, got, ok)
			}
		}
	}
}

// sample is a release with its marks and its age as they are written.
type sample struct {
	Release
	marks []string
	age   string
}

// samples are releases of every combination of marks and every age, with
// versions of different lengths, one of them longer than the header.
func samples() []sample {
	var out []sample
	for i, a := range ages {
		for _, m := range marked {
			r := m.r
			r.Version = []string{"1", "1.3.2", "2.0.0-rc.1"}[i%3]
			r.Published = at(a.d)
			out = append(out, sample{r, m.marks, a.text})
		}
	}
	return append(out, sample{
		Release{Version: "0.0.1", Published: time.Date(2025, 3, 5, 3, 16, 20, 5000, time.FixedZone("", 9*60*60)), Yanked: true},
		[]string{"yanked"}, "550d",
	})
}

func releasesOf(samples []sample) []Release {
	var rs []Release
	for _, s := range samples {
		rs = append(rs, s.Release)
	}
	return rs
}

// A description names the version, its marks if it has any, and its age.
func TestDescribeNamesTheVersionItsMarksAndItsAge(t *testing.T) {
	for _, r := range samples() {
		want := r.Version
		if r.marks != nil {
			want += " (" + strings.Join(r.marks, ", ") + ")"
		}
		want += ", published " + r.age + " ago"
		if got := Describe(r.Release, now); got != want {
			t.Errorf("Describe(%+v) = %q, want %q", r, got, want)
		}
	}
}

// One release is one line of fields two spaces apart: the version, the time
// to the second in UTC, the age, and the marks.
func TestLineReadsBackAsTheRelease(t *testing.T) {
	for _, r := range samples() {
		got := Line(r.Release, now)
		line, ok := strings.CutSuffix(got, "\n")
		fields := strings.Split(line, "  ")
		if !ok || len(fields) != 3 && len(fields) != 4 {
			t.Fatalf("Line(%+v) = %q", r, got)
		}
		published, err := time.Parse("2006-01-02T15:04:05Z", fields[1])
		if err != nil || !published.Equal(r.Published.Truncate(time.Second)) || fields[0] != r.Version || fields[2] != r.age {
			t.Errorf("Line(%+v) = %q", r, got)
		}
		if marks := strings.Join(fields[3:], ""); marks != strings.Join(r.marks, " ") || len(fields) == 4 && marks == "" {
			t.Errorf("Line(%+v) = %q, want the marks %v", r, got, r.marks)
		}
	}
}

// zones are places a time can be given in: the registries write UTC, but a
// time with an offset is as good.
var zones = []*time.Location{time.UTC, time.FixedZone("", 14*60*60), time.FixedZone("", -12*60*60), time.FixedZone("", 5*60*60+45*60)}

// The cells of a release are its version, the day in UTC it was published on,
// its age, and its marks, whatever zone the time is given in. A day begins at
// midnight and holds all of its last second.
func TestCellsAreTheVersionTheDayTheAgeAndTheMarks(t *testing.T) {
	midnight := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	all := append(samples(),
		sample{Release{Version: "v1.0.0", Published: midnight}, nil, "5d"},
		sample{Release{Version: "日本語", Published: midnight.Add(-1), Prerelease: true}, []string{"pre"}, "5d"},
	)
	for _, r := range all {
		for _, zone := range zones {
			given := r.Release
			given.Published = r.Published.In(zone)
			got := cells(given, now)
			if len(got) != 4 || got[0] != r.Version || got[2] != r.age || got[3] != strings.Join(r.marks, " ") {
				t.Fatalf("cells(%+v) = %q", given, got)
			}
			start, err := time.Parse("2006-01-02", got[1])
			if into := r.Published.Sub(start); err != nil || into < 0 || into >= day {
				t.Errorf("cells(%+v) has the day %q", given, got[1])
			}
		}
	}
}

// Rows are lines whose cells start at the same character in every line, at
// least two spaces after the cell before, and no line ends with a space. The
// last column has no header in a table, so it is found from the end of the
// lines that have something in it.
func TestAlignStartsTheCellsOfAColumnTogether(t *testing.T) {
	contents := []string{"", "1", "2.0.0-rc.1", "yanked pre", "日本語", "é"}
	for _, header := range [][]string{{""}, {"ONE", ""}, {"ONE", "TWO", ""}} {
		last := len(header) - 1
		bodies := [][]string{nil}
		for range header {
			var next [][]string
			for _, row := range bodies {
				for _, cell := range contents {
					next = append(next, append(slices.Clone(row), cell))
				}
			}
			bodies = next
		}
		tables := [][][]string{{header}}
		for i, row := range bodies {
			tables = append(tables, [][]string{header, row})
			for _, other := range bodies[i:] {
				tables = append(tables, [][]string{header, row, other}, [][]string{header, other, row})
			}
		}
		for _, rows := range tables {
			var given [][]string
			for _, row := range rows {
				given = append(given, slices.Clone(row))
			}
			got := align(rows)
			if !reflect.DeepEqual(rows, given) {
				t.Fatalf("align changed %q to %q", given, rows)
			}
			lines := strings.Split(got, "\n")
			if len(lines) != len(rows)+1 || lines[len(rows)] != "" {
				t.Fatalf("align(%q) =\n%s", rows, got)
			}
			var starts []int
			for _, name := range header[:last] {
				starts = append(starts, strings.Index(lines[0], name))
			}
			for i, row := range rows {
				if row[last] != "" {
					starts = append(starts, utf8.RuneCountInString(lines[i])-utf8.RuneCountInString(row[last]))
					break
				}
			}
			for i, row := range rows {
				line := []rune(lines[i])
				if len(line) > 0 && line[len(line)-1] == ' ' {
					t.Fatalf("align(%q) has a line that ends with a space: %q", rows, lines[i])
				}
				// Written out from the starts, the row is the line again.
				var want []rune
				for column, start := range starts {
					if column > 0 && start < len(want)+2 {
						t.Fatalf("align(%q) =\n%s\nwith column %d too close to %q", rows, got, column, row[column-1])
					}
					for len(want) < start {
						want = append(want, ' ')
					}
					want = append(want, []rune(row[column])...)
				}
				if strings.TrimRight(string(want), " ") != lines[i] {
					t.Fatalf("align(%q) =\n%s\nwant line %d to be %q", rows, got, i, string(want))
				}
			}
		}
	}
}

// Every column of a table starts where its header does, two spaces past the
// longest cell of the column before it, and no line ends with a space. The
// rows are the releases in the order given.
func TestTableLinesUpWhatItIsGiven(t *testing.T) {
	all := samples()
	for from := range all {
		for size := 0; size <= 3 && from+size <= len(all); size++ {
			rs := all[from : from+size]
			got := Table(releasesOf(rs), now)
			lines := strings.Split(got, "\n")
			if len(lines) != size+2 || lines[size+1] != "" {
				t.Fatalf("Table(%v) =\n%s", rs, got)
			}
			rows := [][]string{{"VERSION", "PUBLISHED", "AGE", ""}}
			for _, r := range rs {
				rows = append(rows, []string{r.Version, r.Published.UTC().Format(time.DateOnly), r.age, strings.Join(r.marks, " ")})
			}
			start := make([]int, 4)
			for column := 1; column < 4; column++ {
				for _, row := range rows {
					start[column] = max(start[column], start[column-1]+len(row[column-1])+2)
				}
			}
			for i, row := range rows {
				line := lines[i]
				if strings.HasSuffix(line, " ") {
					t.Errorf("Table(%v) has a line that ends with a space: %q", rs, line)
				}
				for column, cell := range row {
					end := len(line)
					if column < 3 {
						end = min(end, start[column+1])
					}
					if begin := min(start[column], end); strings.TrimRight(line[begin:end], " ") != cell {
						t.Fatalf("Table(%v) =\n%s\nwant %q in column %d of line %d", rs, got, cell, column, i)
					}
				}
			}
		}
	}
}

// The document of a listing has its registry, its name, how many were cut, and
// its versions in the order given, as an array even when there are none. A
// time is the UTC second it falls in, and an age is the whole seconds that
// have passed, which are none for the future.
func TestDocumentOfHoldsTheListing(t *testing.T) {
	all := samples()
	for from := range all {
		for size := 0; size <= 2 && from+size <= len(all); size++ {
			for _, zone := range zones {
				l := Listing{Registry: "github-releases", Name: "o/日本語", Releases: slices.Clone(releasesOf(all[from : from+size])), More: from}
				for i := range l.Releases {
					l.Releases[i].Published = l.Releases[i].Published.In(zone)
				}
				given := slices.Clone(l.Releases)
				got := documentOf(l, now)
				if !slices.Equal(l.Releases, given) {
					t.Fatalf("documentOf changed %v to %v", given, l.Releases)
				}
				if got.Versions == nil || len(got.Versions) != size {
					t.Fatalf("documentOf(%+v) = %+v", l, got)
				}
				want := document{Registry: "github-releases", Name: "o/日本語", Versions: []entry{}, More: from}
				for i, r := range given {
					e := got.Versions[i]
					second, err := time.Parse("2006-01-02T15:04:05Z", e.Published)
					if into := r.Published.Sub(second); err != nil || into < 0 || into >= time.Second {
						t.Errorf("documentOf(%+v) has the time %q", l, e.Published)
					}
					rest := max(now.Sub(r.Published), 0) - time.Duration(e.AgeSeconds)*time.Second
					if e.AgeSeconds < 0 || rest < 0 || rest >= time.Second {
						t.Errorf("documentOf(%+v) has the age %d", l, e.AgeSeconds)
					}
					want.Versions = append(want.Versions, entry{
						Version: r.Version, Published: e.Published, AgeSeconds: e.AgeSeconds,
						Yanked: r.Yanked, Deprecated: r.Deprecated, Prerelease: r.Prerelease,
					})
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("documentOf(%+v) = %+v, want %+v", l, got, want)
				}
			}
		}
	}
}

// A document is written as JSON that reads back as the same document, one
// line for each field, two spaces deeper for each object or array it is in,
// and one newline after it. Text that JSON has to escape comes back whole.
func TestIndentedReadsBackAsTheDocument(t *testing.T) {
	texts := []string{"", "openai-agents", "@types/node", `a"b`, `a\b`, "<a>&b", "{", "[", "a\nb\tc", "\x00", "\u2028", "日本語", "🎉"}
	var docs []document
	for _, name := range texts {
		for _, version := range texts {
			versions := []entry{}
			for size := range 3 {
				docs = append(docs, document{Registry: "npm", Name: name, Versions: slices.Clone(versions), More: size})
				versions = append(versions, entry{Version: version, Published: "2026-08-19T13:45:19Z", AgeSeconds: 1557272, Yanked: size == 0, Deprecated: size == 1})
			}
		}
	}
	laidOut := func(got string) {
		text, ok := strings.CutSuffix(got, "\n")
		depth := 0
		for line := range strings.SplitSeq(text, "\n") {
			said := strings.TrimLeft(line, " ")
			if strings.HasPrefix(said, "}") || strings.HasPrefix(said, "]") {
				depth--
			}
			if said == "" || len(line)-len(said) != 2*depth {
				t.Fatalf("the line %q is out of place in\n%s", line, got)
			}
			if strings.HasSuffix(said, "{") || strings.HasSuffix(said, "[") {
				depth++
			}
		}
		if !ok || depth != 0 {
			t.Fatalf("%q does not end as a document", got)
		}
	}
	for i, doc := range docs {
		one := indented(doc)
		laidOut(one)
		var back document
		if err := json.Unmarshal([]byte(one), &back); err != nil || !reflect.DeepEqual(back, doc) {
			t.Fatalf("indented(%+v) = %s: %v", doc, one, err)
		}
		packages := map[string][]document{"packages": docs[i:min(i+2, len(docs))]}
		several := indented(packages)
		laidOut(several)
		var all map[string][]document
		if err := json.Unmarshal([]byte(several), &all); err != nil || !reflect.DeepEqual(all, packages) {
			t.Fatalf("indented(%+v) = %s: %v", packages, several, err)
		}
	}
}

// The document decodes into the fields the README names and no others, with
// every release in the order given, and an empty list as an empty array.
func TestJSONReadsBackAsTheReleases(t *testing.T) {
	all := samples()
	for from := range all {
		for size := 0; size <= 2 && from+size <= len(all); size++ {
			rs, more := releasesOf(all[from:from+size]), from
			got := JSON("pypi", `a"b/<c>`, rs, more, now)
			var doc map[string]any
			decoder := json.NewDecoder(bytes.NewReader([]byte(got)))
			decoder.UseNumber()
			if err := decoder.Decode(&doc); err != nil || !strings.HasSuffix(got, "}\n") {
				t.Fatalf("JSON(%v) = %s: %v", rs, got, err)
			}
			versions, isArray := doc["versions"].([]any)
			if !isArray || len(versions) != size || len(doc) != 4 || doc["registry"] != "pypi" || doc["name"] != `a"b/<c>` || doc["more"] != json.Number(strconv.Itoa(more)) {
				t.Fatalf("JSON(%v) = %s", rs, got)
			}
			for i, r := range rs {
				want := map[string]any{
					"version":     r.Version,
					"published":   r.Published.UTC().Format("2006-01-02T15:04:05Z"),
					"age_seconds": json.Number(strconv.Itoa(int(max(now.Sub(r.Published), 0) / time.Second))),
					"yanked":      r.Yanked,
					"deprecated":  r.Deprecated,
					"prerelease":  r.Prerelease,
				}
				if entry, ok := versions[i].(map[string]any); !ok || !maps.Equal(entry, want) {
					t.Fatalf("JSON(%v) has %v, want %v", rs, versions[i], want)
				}
			}
		}
	}
}

// A table of several packages is each one's own table with its name in front,
// in columns that line up, and an empty package takes no row.
func TestTablesPutTheNameInFrontOfEachRow(t *testing.T) {
	rs := releasesOf(samples())
	names := [][2]string{{"pypi", "a"}, {"npm", "@types/node"}, {"github-releases", "o/r"}}
	for size := 0; size <= len(names); size++ {
		for each := 0; each <= 3; each++ {
			var ls []Listing
			want := []string{"PACKAGE VERSION PUBLISHED AGE"}
			for i, name := range names[:size] {
				l := Listing{Registry: name[0], Name: name[1], Releases: rs[i : i+each]}
				ls = append(ls, l)
				for _, row := range strings.Split(Table(l.Releases, now), "\n")[1 : each+1] {
					want = append(want, name[0]+":"+name[1]+" "+strings.Join(strings.Fields(row), " "))
				}
			}
			lines := strings.Split(strings.TrimSuffix(Tables(ls, now), "\n"), "\n")
			var got []string
			for _, line := range lines {
				got = append(got, strings.Join(strings.Fields(line), " "))
				// The dates begin under their header.
				if at := strings.Index(lines[0], "PUBLISHED"); line[at-2:at] != "  " || line[at] == ' ' || strings.HasSuffix(line, " ") {
					t.Errorf("Tables(%v) has %q out of line", ls, line)
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("Tables(%v) has %q, want %q", ls, got, want)
			}
		}
	}
}

// The document of several packages holds each one's own document.
func TestJSONsHoldTheDocumentOfEach(t *testing.T) {
	rs := releasesOf(samples())
	for size := 0; size <= 3; size++ {
		ls := []Listing{}
		want := []any{}
		for i := range size {
			l := Listing{Registry: "npm", Name: strconv.Itoa(i), Releases: rs[:i], More: i}
			ls = append(ls, l)
			var d any
			if err := json.Unmarshal([]byte(JSON(l.Registry, l.Name, l.Releases, l.More, now)), &d); err != nil {
				t.Fatal(err)
			}
			want = append(want, d)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(JSONs(ls, now)), &got); err != nil || !reflect.DeepEqual(got, map[string]any{"packages": want}) {
			t.Fatalf("JSONs(%v) = %v, %v; want %v", ls, got, err, want)
		}
	}
}

func TestMoreOfSeveralAgreesWithTheirNumber(t *testing.T) {
	for n, want := range map[int]string{1: "1 package has", 2: "2 packages have", 30: "30 packages have"} {
		if got := MoreOfSeveral(n); got != want+" more versions; pass -n N or --all to see them" {
			t.Errorf("MoreOfSeveral(%d) = %q", n, got)
		}
	}
}

func TestMoreAgreesWithHowManyWereCut(t *testing.T) {
	for n, want := range map[int]string{
		1:    "1 more version; pass -n N or --all to see it",
		2:    "2 more versions; pass -n N or --all to see them",
		21:   "21 more versions; pass -n N or --all to see them",
		3796: "3796 more versions; pass -n N or --all to see them",
	} {
		if got := More(n); got != want {
			t.Errorf("More(%d) = %q, want %q", n, got, want)
		}
	}
}

// Every registry there is, with what an empty list from it means.
func TestNoVersionsOfEveryRegistry(t *testing.T) {
	for registry, want := range map[string]string{
		"github-releases": "no releases published (the repository may have tags but no releases)",
		"pypi":            "no versions with a publish date",
		"npm":             "no versions with a publish date",
	} {
		if got := NoVersions(registry); got != want {
			t.Errorf("NoVersions(%q) = %q, want %q", registry, got, want)
		}
	}
}
