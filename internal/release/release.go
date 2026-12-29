// Package release holds one version's publish facts and turns a list of them
// into the table, the one-line form, and the JSON document. Nothing here does
// I/O; the registries decode their own responses into Release values.
package release

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Release is one version of a package with the moment it was published.
type Release struct {
	Version    string
	Published  time.Time
	Yanked     bool
	Deprecated bool
	Prerelease bool
}

// Marks lists the flags shown at the end of a row, in a fixed order.
func (r Release) Marks() []string {
	var m []string
	if r.Yanked {
		m = append(m, "yanked")
	}
	if r.Deprecated {
		m = append(m, "deprecated")
	}
	if r.Prerelease {
		m = append(m, "pre")
	}
	return m
}

// Window narrows a list to a range of publish dates. MinAge keeps versions
// published at least that long ago; Since keeps versions published within
// that long. The Set flags tell an unset option from a zero one. The Text
// fields hold the durations as the caller typed them, so a message can quote
// "2w" rather than the 336h it parsed to.
type Window struct {
	MinAge     time.Duration
	MinAgeSet  bool
	MinAgeText string
	Since      time.Duration
	SinceSet   bool
	SinceText  string
}

// Keep reports whether r falls inside the window as of now. Both edges are
// inclusive, so a version published exactly one day ago passes --min-age 1d.
func (w Window) Keep(r Release, now time.Time) bool {
	if w.MinAgeSet && r.Published.After(now.Add(-w.MinAge)) {
		return false
	}
	if w.SinceSet && r.Published.Before(now.Add(-w.Since)) {
		return false
	}
	return true
}

// Filter returns the releases inside w.
func Filter(rs []Release, now time.Time, w Window) []Release {
	var out []Release
	for _, r := range rs {
		if w.Keep(r, now) {
			out = append(out, r)
		}
	}
	return out
}

// Unmarked keeps versions without registry marks. It does not model any
// particular dependency updater's rules, which can depend on the current pin.
func Unmarked(rs []Release) []Release {
	var out []Release
	for _, r := range rs {
		if len(r.Marks()) == 0 {
			out = append(out, r)
		}
	}
	return out
}

// UnmarkedNote explains an empty result to a caller who passed --unmarked
// when every version the window kept is marked, naming the newest of them
// with its marks. It returns "" when an unmarked version remains or nothing
// was kept, since the window's own note covers that case.
func UnmarkedNote(rs []Release, now time.Time) string {
	var newest *Release
	for i, r := range rs {
		if len(r.Marks()) == 0 {
			return ""
		}
		if newest == nil || r.Published.After(newest.Published) {
			newest = &rs[i]
		}
	}
	if newest == nil {
		return ""
	}
	return fmt.Sprintf("every version left is marked; newest is %s; drop --unmarked to see them", Describe(*newest, now))
}

// Note explains an empty result to a caller who narrowed the list with a
// window: which edge emptied it, and the nearest version that edge dropped.
// It returns "" when versions remain or when no window was set, so a caller
// can print whatever comes back and nothing otherwise. rs holds at least one
// version: a registry that returned none is worded by NoVersions instead. A
// window that can never match is not handled here either: the flags are
// refused before a registry is read.
//
// The nearest version is the newest one the window dropped. MinAge drops the
// newest versions and Since the oldest, so that version is a MinAge casualty
// whenever MinAge dropped anything, which is the half a caller can wait out.
// With both edges set, the line names both: older versions can exist that
// Since dropped, so saying only that none is older than MinAge would be
// false.
func Note(rs []Release, now time.Time, w Window) string {
	if !w.MinAgeSet && !w.SinceSet {
		return ""
	}
	var nearest *Release
	for i, r := range rs {
		if w.Keep(r, now) {
			return ""
		}
		if nearest == nil || r.Published.After(nearest.Published) {
			nearest = &rs[i]
		}
	}
	tooNew := w.MinAgeSet && nearest.Published.After(now.Add(-w.MinAge))
	var head string
	switch {
	case tooNew && w.SinceSet:
		head = fmt.Sprintf("no version published in the last %s is older than %s", w.SinceText, w.MinAgeText)
	case tooNew || !w.SinceSet:
		head = fmt.Sprintf("no version is older than %s", w.MinAgeText)
	default:
		head = fmt.Sprintf("no version published in the last %s", w.SinceText)
	}
	label := "latest"
	if tooNew {
		label = "newest"
	}
	return fmt.Sprintf("%s; %s is %s", head, label, Describe(*nearest, now))
}

// NoVersions explains a package the registry has with nothing to list, so
// that an empty table is never the whole answer. On GitHub this is a
// repository that tags without ever publishing a release, which is common
// enough to name; on the other two nothing empties the list once the
// package itself was found except a version whose files carry no date, so
// that is what the wording says.
func NoVersions(registry string) string {
	if registry == "github-releases" {
		return "no releases published (the repository may have tags but no releases)"
	}
	return "no versions with a publish date"
}

// Sort orders newest first. Versions published at the same instant are
// ordered by version string, descending, so the output is stable.
func Sort(rs []Release) {
	slices.SortStableFunc(rs, func(a, b Release) int {
		return cmp.Or(b.Published.Compare(a.Published), cmp.Compare(b.Version, a.Version))
	})
}

// Limit keeps the first n releases and reports how many were cut. n <= 0
// keeps everything.
func Limit(rs []Release, n int) ([]Release, int) {
	if n <= 0 || len(rs) <= n {
		return rs, 0
	}
	return rs[:n], len(rs) - n
}

// Age renders how long ago t was, as of now: days from one day up, hours
// from one hour up, minutes from one minute up, seconds below that. A
// future t reads as 0s.
func Age(now, t time.Time) string {
	d := max(now.Sub(t), 0)
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours())/24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
}

// Find is the release whose version is v, spelled exactly as the registry
// spells it. ok is false when there is none.
func Find(rs []Release, v string) (r Release, ok bool) {
	i := slices.IndexFunc(rs, func(c Release) bool { return c.Version == v })
	if i < 0 {
		return Release{}, false
	}
	return rs[i], true
}

// Latest is the release published most recently. ok is false for an empty
// list, which is what a package with no usable versions comes back as.
func Latest(rs []Release) (r Release, ok bool) {
	if len(rs) == 0 {
		return Release{}, false
	}
	return slices.MaxFunc(rs, func(a, b Release) int { return a.Published.Compare(b.Published) }), true
}

// Describe names one release for a message that has no table under it: the
// version, its marks, and how long ago it went out. The marks are spelled
// out because these messages print alone, so there is no row to read them
// from.
func Describe(r Release, now time.Time) string {
	s := r.Version
	if m := r.Marks(); len(m) > 0 {
		s += " (" + strings.Join(m, ", ") + ")"
	}
	return fmt.Sprintf("%s, published %s ago", s, Age(now, r.Published))
}

// Table renders the list as aligned columns with a header. Dates are shown
// to the day; the time of day is in the one-line form and in JSON.
func Table(rs []Release, now time.Time) string {
	rows := [][]string{{"VERSION", "PUBLISHED", "AGE", ""}}
	for _, r := range rs {
		rows = append(rows, cells(r, now))
	}
	return align(rows)
}

// Listing is what one of several packages has to show: its registry and
// name, its versions in the order to print, and how many the limit cut.
type Listing struct {
	Registry string
	Name     string
	Releases []Release
	More     int
}

// Tables renders the listings as one table, whose first column says which
// package a row is about.
func Tables(ls []Listing, now time.Time) string {
	rows := [][]string{{"PACKAGE", "VERSION", "PUBLISHED", "AGE", ""}}
	for _, l := range ls {
		for _, r := range l.Releases {
			rows = append(rows, append([]string{l.Registry + ":" + l.Name}, cells(r, now)...))
		}
	}
	return align(rows)
}

// cells are the columns of a table that r fills, its marks last.
func cells(r Release, now time.Time) []string {
	return []string{r.Version, r.Published.UTC().Format("2006-01-02"), Age(now, r.Published), strings.Join(r.Marks(), " ")}
}

// align joins the cells of every row, each as wide as the longest in its
// column.
func align(rows [][]string) string {
	width := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			width[i] = max(width[i], len(cell))
		}
	}
	var b strings.Builder
	for _, row := range rows {
		var line strings.Builder
		for i, cell := range row {
			fmt.Fprintf(&line, "%-*s  ", width[i], cell)
		}
		b.WriteString(strings.TrimRight(line.String(), " "))
		b.WriteByte('\n')
	}
	return b.String()
}

// Line renders one release on one line, with the full timestamp.
func Line(r Release, now time.Time) string {
	line := fmt.Sprintf("%s  %s  %s", r.Version, r.Published.UTC().Format(time.RFC3339), Age(now, r.Published))
	if m := r.Marks(); len(m) > 0 {
		line += "  " + strings.Join(m, " ")
	}
	return line + "\n"
}

// More says how many versions the limit cut. It goes next to Note on
// stderr, so stdout carries the table alone and a caller can read the rows
// with awk; the wording is a sentence with its remediation, like the rest
// of the lines there.
func More(n int) string {
	if n == 1 {
		return "1 more version; pass -n N or --all to see it"
	}
	return fmt.Sprintf("%d more versions; pass -n N or --all to see them", n)
}

// MoreOfSeveral says of how many packages the limit cut versions.
func MoreOfSeveral(packages int) string {
	if packages == 1 {
		return "1 package has more versions; pass -n N or --all to see them"
	}
	return fmt.Sprintf("%d packages have more versions; pass -n N or --all to see them", packages)
}

type document struct {
	Registry string  `json:"registry"`
	Name     string  `json:"name"`
	Versions []entry `json:"versions"`
	More     int     `json:"more"`
}

type entry struct {
	Version    string `json:"version"`
	Published  string `json:"published"`
	AgeSeconds int64  `json:"age_seconds"`
	Yanked     bool   `json:"yanked"`
	Deprecated bool   `json:"deprecated"`
	Prerelease bool   `json:"prerelease"`
}

// JSON renders the list as one document. Timestamps are ISO 8601 in UTC and
// age is in whole seconds, so a caller can compare without parsing the table.
func JSON(registry, name string, rs []Release, more int, now time.Time) string {
	return indented(documentOf(Listing{Registry: registry, Name: name, Releases: rs, More: more}, now))
}

// JSONs renders the listings as one document, whose packages array holds for
// each what JSON renders for one.
func JSONs(ls []Listing, now time.Time) string {
	docs := []document{}
	for _, l := range ls {
		docs = append(docs, documentOf(l, now))
	}
	return indented(map[string][]document{"packages": docs})
}

func documentOf(l Listing, now time.Time) document {
	doc := document{Registry: l.Registry, Name: l.Name, Versions: []entry{}, More: l.More}
	for _, r := range l.Releases {
		age := max(now.Sub(r.Published), 0)
		doc.Versions = append(doc.Versions, entry{
			Version:    r.Version,
			Published:  r.Published.UTC().Format(time.RFC3339),
			AgeSeconds: int64(age.Seconds()),
			Yanked:     r.Yanked,
			Deprecated: r.Deprecated,
			Prerelease: r.Prerelease,
		})
	}
	return doc
}

func indented(doc any) string {
	// A document holds only strings, numbers, and booleans, so Marshal
	// cannot fail.
	b, _ := json.MarshalIndent(doc, "", "  ")
	return string(b) + "\n"
}
