package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iwamot/pkgwhen/internal/release"
	"github.com/iwamot/pkgwhen/internal/spec"
)

const day = 24 * time.Hour

// argUnit is one thing a command line may say: its words, what it sets, the
// package it names, the option it is when that one does not go with a
// version, and the error it causes by itself, if any.
type argUnit struct {
	argv  []string
	set   func(*cliArgs)
	spec  spec.Spec
	dead  string
	wrong string
}

func minAge(text string, d time.Duration) argUnit {
	return argUnit{argv: []string{"--min-age", text}, dead: "--min-age", set: func(a *cliArgs) {
		a.window.MinAge, a.window.MinAgeSet, a.window.MinAgeText = d, true, text
	}}
}

func since(text string, d time.Duration) argUnit {
	return argUnit{argv: []string{"--since", text}, dead: "--since", set: func(a *cliArgs) {
		a.window.Since, a.window.SinceSet, a.window.SinceText = d, true, text
	}}
}

var argUnits = []argUnit{
	{argv: []string{"pypi:openai-agents"}, spec: spec.Spec{Registry: "pypi", Name: "openai-agents"}},
	{argv: []string{"npm:@types/node@22.0.0"}, spec: spec.Spec{Registry: "npm", Name: "@types/node", Version: "22.0.0"}},
	minAge("1d", day),
	minAge("36h", 36*time.Hour),
	minAge("7d", 7*day),
	since("1d", day),
	since("2w", 14*day),
	since("30d", 30*day),
	{argv: []string{"--unmarked"}, dead: "--unmarked", set: func(a *cliArgs) { a.unmarked = true }},
	{argv: []string{"-n", "5"}, dead: "-n", set: func(a *cliArgs) { a.limit = 5 }},
	{argv: []string{"-n", "20"}, dead: "-n", set: func(a *cliArgs) { a.limit = 20 }},
	{argv: []string{"--all"}, dead: "--all", set: func(a *cliArgs) { a.limit = 0 }},
	{argv: []string{"--json"}, set: func(a *cliArgs) { a.asJSON = true }},
	{argv: []string{"-h"}, set: func(a *cliArgs) { a.showHelp = true }},
	{argv: []string{"--help"}, set: func(a *cliArgs) { a.showHelp = true }},
	{argv: []string{"-v"}, set: func(a *cliArgs) { a.showVersion = true }},
	{argv: []string{"--version"}, set: func(a *cliArgs) { a.showVersion = true }},
	{argv: []string{"--instructions"}, set: func(a *cliArgs) { a.showInstructions = true }},
	{argv: []string{"openai-agents"}, wrong: `"openai-agents": want REGISTRY:NAME[@VERSION], where REGISTRY is pypi, npm, github-releases`},
	{argv: []string{"--bogus"}, wrong: "unknown flag \"--bogus\"; run `pkgwhen --help` for the options"},
	{argv: []string{"-n", "0"}, wrong: `-n needs a positive integer, got "0"`},
	{argv: []string{"-n", "x"}, wrong: `-n needs a positive integer, got "x"`},
	{argv: []string{"--min-age", "1m"}, wrong: `--min-age: "1m": m could mean minutes or months; use h, d, or w`},
	{argv: []string{"--since", "soon"}, wrong: `--since: "soon": unknown unit "n"; use h, d, or w`},
}

// argEndings are what a command line may end with: nothing more, or an
// option with its value missing.
var argEndings = []argUnit{
	{},
	{argv: []string{"-n"}, wrong: "-n needs a value"},
	{argv: []string{"--min-age"}, wrong: "--min-age needs a value"},
	{argv: []string{"--since"}, wrong: "--since needs a value"},
}

// Every command line of up to three units and an ending is read as what its
// units say, in whatever order they come, or is refused for something that is
// wrong with it. Options that contradict each other are refused only for a
// list of versions: without a package the package is what is missing, and with
// a version none of them applies.
func TestParseArgsReadsWhatTheUnitsSay(t *testing.T) {
	var lines [][]argUnit
	frontier := [][]argUnit{nil}
	for range 4 {
		var next [][]argUnit
		for _, line := range frontier {
			for _, ending := range argEndings {
				lines = append(lines, append(slices.Clone(line), ending))
			}
			for _, u := range argUnits {
				next = append(next, append(slices.Clone(line), u))
			}
		}
		frontier = next
	}
	for _, units := range lines {
		want := cliArgs{limit: 20}
		var argv, wrong, specs []string
		dead := map[string]bool{}
		for _, u := range units {
			argv = append(argv, u.argv...)
			if u.wrong != "" {
				wrong = append(wrong, u.wrong)
			}
			if u.dead != "" {
				dead[u.dead] = true
			}
			if u.set != nil {
				u.set(&want)
			}
			if u.spec.Name != "" {
				want.specs = append(want.specs, u.spec)
			}
			if len(u.argv) > 0 && !strings.HasPrefix(u.argv[0], "-") {
				specs = append(specs, u.argv[0])
			}
		}
		w := want.window
		switch {
		case len(specs) > 1 && slices.Contains(specs, "npm:@types/node@22.0.0"):
			wrong = append(wrong, "npm:@types/node@22.0.0: @VERSION takes one package per call; drop the @VERSION or ask for it on its own")
		case len(specs) == 0:
			if !want.showHelp && !want.showVersion && !want.showInstructions {
				wrong = append(wrong, "no package given; want REGISTRY:NAME[@VERSION]")
			}
		case len(want.specs) == 1 && want.specs[0].Version != "":
			if len(dead) > 0 {
				wrong = append(wrong, deadMessage(inHelpOrder(dead)))
			}
		default:
			if dead["-n"] && dead["--all"] {
				wrong = append(wrong, "-n and --all contradict each other; drop one")
			}
			if w.MinAgeSet && w.SinceSet && w.MinAge > w.Since {
				wrong = append(wrong, fmt.Sprintf("--min-age %s is longer than --since %s; nothing can match", w.MinAgeText, w.SinceText))
			}
		}
		given := slices.Clone(argv)
		got, err := parseArgs(argv)
		if !slices.Equal(argv, given) {
			t.Fatalf("parseArgs changed %q to %q", given, argv)
		}
		if len(wrong) == 0 {
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("parseArgs(%q) = %+v, %v; want %+v", argv, got, err, want)
			}
			continue
		}
		if err == nil || !slices.Contains(wrong, err.Error()) || !reflect.DeepEqual(got, cliArgs{}) {
			t.Fatalf("parseArgs(%q) = %+v, %v; want one of %q", argv, got, err, wrong)
		}
	}
}

// listOptions are the options that narrow a list, in the order --help has
// them.
var listOptions = []string{"--min-age", "--since", "--unmarked", "-n", "--all"}

func inHelpOrder(names map[string]bool) []string {
	var out []string
	for _, name := range listOptions {
		if names[name] {
			out = append(out, name)
		}
	}
	return out
}

// deadMessage is the refusal for the options that narrow a list, up to three
// of them.
func deadMessage(names []string) string {
	switch len(names) {
	case 1:
		return names[0] + " does not apply with @VERSION; drop the flag or the @VERSION"
	case 2:
		return names[0] + " and " + names[1] + " do not apply with @VERSION; drop them or the @VERSION"
	default:
		return names[0] + ", " + names[1] + " and " + names[2] + " do not apply with @VERSION; drop them or the @VERSION"
	}
}

// Whichever three of the options that narrow a list are given with a version,
// in whichever order, the refusal names them in the order --help has them.
func TestParseArgsNamesTheOptionsAVersionLeavesDead(t *testing.T) {
	values := map[string]string{"--min-age": "7d", "--since": "1d", "-n": "3"}
	for _, a := range listOptions {
		for _, b := range listOptions {
			for _, c := range listOptions {
				argv := []string{"pypi:a@1.2.3"}
				given := map[string]bool{}
				for _, name := range []string{a, b, c} {
					given[name] = true
					argv = append(argv, name)
					if value, ok := values[name]; ok {
						argv = append(argv, value)
					}
				}
				if _, err := parseArgs(argv); err == nil || err.Error() != deadMessage(inHelpOrder(given)) {
					t.Fatalf("parseArgs(%q) err = %v, want %q", argv, err, deadMessage(inHelpOrder(given)))
				}
			}
		}
	}
}

// The refusal names every option once in the order given, as a sentence that
// agrees with how many there are.
func TestDeadOptionsErrorNamesEveryOption(t *testing.T) {
	for mask := 1; mask < 1<<len(listOptions); mask++ {
		var names []string
		for i, name := range listOptions {
			if mask>>i&1 == 1 {
				names = append(names, name)
			}
		}
		got := deadOptionsError(names).Error()
		list, isOne := strings.CutSuffix(got, " does not apply with @VERSION; drop the flag or the @VERSION")
		list, areMany := strings.CutSuffix(list, " do not apply with @VERSION; drop them or the @VERSION")
		if isOne != (len(names) == 1) || areMany != (len(names) > 1) || strings.Count(list, " and ") != min(1, len(names)-1) {
			t.Errorf("deadOptionsError(%q) = %q", names, got)
		}
		if said := strings.Split(strings.ReplaceAll(list, " and ", ", "), ", "); !slices.Equal(said, names) {
			t.Errorf("deadOptionsError(%q) = %q names %q", names, got, said)
		}
	}
}

func TestResolveVersionPrefersTheInjectedVersionThenTheRecordedOne(t *testing.T) {
	// Build info a binary may carry, with the version it names when nothing
	// was injected. Without a recorded version the default stays, and only a
	// leading v is dropped from one: a v inside belongs to the version.
	sources := []struct {
		info *debug.BuildInfo
		want string
	}{
		{nil, devVersion},
		{&debug.BuildInfo{}, devVersion},
		{&debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, devVersion},
		{&debug.BuildInfo{Main: debug.Module{Version: "0.0.3"}}, "0.0.3"},
		{&debug.BuildInfo{Main: debug.Module{Version: "v0.0.3"}}, "0.0.3"},
		{&debug.BuildInfo{Main: debug.Module{Version: "v9"}}, "9"},
		{&debug.BuildInfo{Main: debug.Module{Version: "9.9.9"}}, "9.9.9"},
		{&debug.BuildInfo{Main: debug.Module{Version: "v1.0.0-dev"}}, "1.0.0-dev"},
		{&debug.BuildInfo{Main: debug.Module{Version: "v1.2.3-preview.v4+build.v5"}}, "1.2.3-preview.v4+build.v5"},
		{&debug.BuildInfo{Main: debug.Module{Version: "vv1.0.0"}}, "v1.0.0"},
		{&debug.BuildInfo{Main: debug.Module{Version: "v" + devVersion}}, devVersion},
	}
	// A version injected at build time is used as it is, whatever was recorded.
	injected := []string{"1.2.3", "v1.2.3", "9.9.9", "1.0.0-dev", "0.0.0"}
	for _, source := range sources {
		var given debug.BuildInfo
		if source.info != nil {
			given = *source.info
		}
		if got := resolveVersion(devVersion, source.info); got != source.want {
			t.Errorf("info=%+v: resolveVersion(devVersion) = %q, want %q", source.info, got, source.want)
		}
		for _, version := range injected {
			if got := resolveVersion(version, source.info); got != version {
				t.Errorf("info=%+v: resolveVersion(%q) = %q, want it unchanged", source.info, version, got)
			}
		}
		if source.info != nil && !reflect.DeepEqual(*source.info, given) {
			t.Errorf("info changed to %+v", source.info)
		}
	}
}

// Of the options that ask about pkgwhen itself, the first in this order is
// answered whichever of the later ones and whatever else is given with it.
// Without any of them there is nothing to print.
func TestInfoTextAnswersTheFirstOptionAlone(t *testing.T) {
	for _, version := range []string{devVersion, "1.2.3", ""} {
		options := []struct {
			ask  func(*cliArgs)
			text string
		}{
			{func(a *cliArgs) { a.showHelp = true }, helpText},
			{func(a *cliArgs) { a.showVersion = true }, version + "\n"},
			{func(a *cliArgs) { a.showInstructions = true }, instructionsText},
		}
		for _, rest := range []cliArgs{
			{},
			{limit: 20, specs: []spec.Spec{{Registry: "npm", Name: "foo"}}},
			{asJSON: true, unmarked: true, specs: []spec.Spec{{Registry: "pypi", Name: "foo", Version: "1.0"}}},
		} {
			if got := infoText(rest, version); got != "" {
				t.Errorf("infoText(%+v, %q) = %q, want nothing", rest, version, got)
			}
			for i, first := range options {
				later := options[i+1:]
				for mask := range 1 << len(later) {
					a := rest
					first.ask(&a)
					for j, option := range later {
						if mask>>j&1 == 1 {
							option.ask(&a)
						}
					}
					if got := infoText(a, version); got != first.text {
						t.Errorf("infoText(%+v, %q) = %q, want %q", a, version, got, first.text)
					}
				}
			}
		}
	}
}

var now = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)

func ago(version string, d time.Duration) release.Release {
	return release.Release{Version: version, Published: now.Add(-d)}
}

func marked(r release.Release, mark func(*release.Release)) release.Release {
	mark(&r)
	return r
}

// pool are the releases lists are made of: published at different times, some
// of them marked.
var pool = []release.Release{
	ago("3.0.0", 2*time.Hour),
	marked(ago("2.1.0", 12*time.Hour), func(r *release.Release) { r.Deprecated = true }),
	marked(ago("1.3.2", day), func(r *release.Release) { r.Yanked = true }),
	marked(ago("2.0.0-rc1", 2*day), func(r *release.Release) { r.Prerelease = true }),
	ago("1.1.0", 10*day),
	ago("1.0.0", 45*day),
}

// described is how a message names each release of pool.
var described = map[string]string{
	"3.0.0":     "3.0.0, published 2h ago",
	"2.1.0":     "2.1.0 (deprecated), published 12h ago",
	"1.3.2":     "1.3.2 (yanked), published 1d ago",
	"2.0.0-rc1": "2.0.0-rc1 (pre), published 2d ago",
	"1.1.0":     "1.1.0, published 10d ago",
	"1.0.0":     "1.0.0, published 45d ago",
}

// newestOf is the release of rs published last.
func newestOf(rs []release.Release) (r release.Release, ok bool) {
	for _, r := range pool {
		if slices.Contains(rs, r) {
			return r, true
		}
	}
	return release.Release{}, false
}

// lists are every subset of pool, newest first and in two other orders, as
// GitHub can return them.
func lists() [][]release.Release {
	var out [][]release.Release
	for mask := range 1 << len(pool) {
		var rs []release.Release
		for i, r := range pool {
			if mask>>i&1 == 1 {
				rs = append(rs, r)
			}
		}
		out = append(out, rs)
		if len(rs) > 1 {
			back := slices.Clone(rs)
			slices.Reverse(back)
			out = append(out, back, append(slices.Clone(rs[1:]), rs[0]))
		}
	}
	return out
}

// What is missing from a package that exists is the version.
func TestMissingIsTheVersionWhenThePackageExists(t *testing.T) {
	for exists, want := range map[bool]lookup{true: lookupNoVersion, false: lookupNoPackage} {
		if got := missing(exists); got != want {
			t.Errorf("missing(%v) = %v, want %v", exists, got, want)
		}
	}
}

// A version is found when the list has it: on PyPI under any spelling of it, on
// GitHub with or without the leading "v", the same spelling first, and on npm
// only under the same one. Otherwise it is the version that is
// missing from a package that exists, with the list to name the latest from,
// or the package itself.
func TestFromListTellsAMissingVersionFromAMissingPackage(t *testing.T) {
	// asked are versions to look for, with the one each finds by its exact
	// spelling, the one it finds on PyPI and the one it finds on GitHub.
	asked := []struct{ version, exact, onPyPI, onGitHub string }{
		{"3.0.0", "3.0.0", "3.0.0", "3.0.0"},
		{"v3.0.0", "", "3.0.0", "3.0.0"},
		{"1.0", "", "1.0.0", ""},
		{"1.0.0", "1.0.0", "1.0.0", "1.0.0"},
		{"2.0.0rc1", "", "2.0.0-rc1", ""},
		{"2.32", "", "2.32.0", ""},
		{"2.32.0", "2.32.0", "2.32.0", "2.32.0"},
		{"v2.32.0", "", "2.32.0", "2.32.0"},
		{"9.9.9", "", "", ""},
		{"latest", "", "", ""},
	}
	for _, some := range lists() {
		for _, rs := range [][]release.Release{some, append(slices.Clone(some), ago("2.32.0", 20*day))} {
			for _, q := range asked {
				for registry, finds := range map[string]string{"pypi": q.onPyPI, "npm": q.exact, "github-releases": q.onGitHub} {
					for exists, absent := range map[bool]lookup{true: lookupNoVersion, false: lookupNoPackage} {
						s := spec.Spec{Registry: registry, Name: "foo", Version: q.version}
						saved := slices.Clone(rs)
						r, kind, others := fromList(s, rs, exists)
						if !slices.Equal(rs, saved) {
							t.Fatalf("fromList(%s) changed %v to %v", s, saved, rs)
						}
						at := slices.IndexFunc(rs, func(r release.Release) bool { return r.Version == finds })
						if at >= 0 {
							if r != rs[at] || kind != lookupFound || others != nil {
								t.Fatalf("fromList(%s, %v, %v) = %v, %v, %v; want %s found", s, rs, exists, r, kind, others, finds)
							}
						} else if r != (release.Release{}) || kind != absent || !slices.Equal(others, rs) {
							t.Fatalf("fromList(%s, %v, %v) = %v, %v, %v; want %v and the list", s, rs, exists, r, kind, others, absent)
						}
					}
				}
			}
		}
	}
}

// Tags usually have a leading "v" that the version asked for has not. Where a
// list has both spellings, each finds its own.
func TestFromListFindsATagOnGitHubWithOrWithoutTheV(t *testing.T) {
	plain, tagged := ago("4.1.0", day), ago("v4.1.0", 2*day)
	for _, some := range lists() {
		for _, c := range []struct {
			has         []release.Release
			asked, want string
		}{
			{[]release.Release{tagged}, "4.1.0", "v4.1.0"},
			{[]release.Release{tagged}, "v4.1.0", "v4.1.0"},
			{[]release.Release{plain}, "v4.1.0", "4.1.0"},
			{[]release.Release{plain, tagged}, "4.1.0", "4.1.0"},
			{[]release.Release{plain, tagged}, "v4.1.0", "v4.1.0"},
			{[]release.Release{tagged, plain}, "4.1.0", "4.1.0"},
			{[]release.Release{tagged, plain}, "v4.1.0", "v4.1.0"},
		} {
			rs := append(slices.Clone(some), c.has...)
			s := spec.Spec{Registry: "github-releases", Name: "o/r", Version: c.asked}
			r, kind, others := fromList(s, rs, true)
			if r.Version != c.want || kind != lookupFound || others != nil {
				t.Fatalf("fromList(%s, %v) = %v, %v, %v; want %s found", s, rs, r, kind, others, c.want)
			}
		}
	}
}

// decoded is the JSON document read back.
type decoded struct {
	Registry, Name string
	Versions       []struct{ Version string }
	More           int
}

func versionsIn(t *testing.T, document string) (versions []string, more int) {
	t.Helper()
	var d decoded
	if err := json.Unmarshal([]byte(document), &d); err != nil {
		t.Fatalf("%q does not decode: %v", document, err)
	}
	if d.Registry != "npm" || d.Name != "foo" {
		t.Fatalf("the document is about %s:%s", d.Registry, d.Name)
	}
	for _, v := range d.Versions {
		versions = append(versions, v.Version)
	}
	return versions, d.More
}

// rowsIn are the versions in the first column of a table, below its header.
func rowsIn(table string) []string {
	var versions []string
	for _, line := range strings.Split(strings.TrimSuffix(table, "\n"), "\n")[1:] {
		version, _, _ := strings.Cut(line, " ")
		versions = append(versions, version)
	}
	return versions
}

var windows = []release.Window{
	{},
	{MinAge: 7 * day, MinAgeSet: true, MinAgeText: "7d"},
	{MinAge: 365 * day, MinAgeSet: true, MinAgeText: "365d"},
	{Since: 36 * time.Hour, SinceSet: true, SinceText: "36h"},
	{Since: time.Hour, SinceSet: true, SinceText: "1h"},
	{MinAge: day, MinAgeSet: true, MinAgeText: "1d", Since: 14 * day, SinceSet: true, SinceText: "2w"},
}

// inside reports whether w keeps r.
func inside(w release.Window, r release.Release) bool {
	age := now.Sub(r.Published)
	return (!w.MinAgeSet || age >= w.MinAge) && (!w.SinceSet || age <= w.Since)
}

// windowNote is the note for a window that dropped everything, newest being
// the newest version it dropped.
func windowNote(w release.Window, newest release.Release) string {
	name := described[newest.Version]
	switch {
	case !w.MinAgeSet || now.Sub(newest.Published) >= w.MinAge:
		return "no version published in the last " + w.SinceText + "; latest is " + name
	case w.SinceSet:
		return "no version published in the last " + w.SinceText + " is older than " + w.MinAgeText + "; newest is " + name
	}
	return "no version is older than " + w.MinAgeText + "; newest is " + name
}

// There is one note when a list has nothing to show, and none when it has.
// An empty list is not blamed on the window.
func TestNotesGiveTheReasonAListIsEmpty(t *testing.T) {
	for _, rs := range lists() {
		for _, w := range windows {
			for registry, empty := range map[string]string{
				"pypi":            "no versions with a publish date",
				"npm":             "no versions with a publish date",
				"github-releases": "no releases published (the repository may have tags but no releases)",
			} {
				var want []string
				newest, ok := newestOf(rs)
				if !ok {
					want = []string{empty}
				} else if !slices.ContainsFunc(rs, func(r release.Release) bool { return inside(w, r) }) {
					want = []string{windowNote(w, newest)}
				}
				if got := notes(registry, rs, now, w); !slices.Equal(got, want) {
					t.Fatalf("notes(%s, %v, %+v) = %q, want %q", registry, rs, w, got, want)
				}
			}
		}
	}
}

// What is shown of an answer is its registry and name, the versions inside
// the window, without the marked ones when those are not wanted, newest first
// up to the limit, and how many the limit cut. The one reason that comes with
// it says why there are none, and there is no reason when there are some. The
// answer itself stays as it was.
func TestListingIsTheNewestThatMatchOrTheReasonThereAreNone(t *testing.T) {
	specs := map[spec.Spec]string{
		{Registry: "pypi", Name: "foo"}:                       "no versions with a publish date",
		{Registry: "npm", Name: "@types/node"}:                "no versions with a publish date",
		{Registry: "github-releases", Name: "iwamot/pkgwhen"}: "no releases published (the repository may have tags but no releases)",
	}
	for _, rs := range lists() {
		for _, w := range windows {
			for _, unmarked := range []bool{false, true} {
				var inWindow, matching []release.Release
				// pool is newest first, so what is taken from it is too.
				for _, r := range pool {
					if !slices.Contains(rs, r) || !inside(w, r) {
						continue
					}
					inWindow = append(inWindow, r)
					if !unmarked || !r.Yanked && !r.Deprecated && !r.Prerelease {
						matching = append(matching, r)
					}
				}
				for _, limit := range []int{0, 1, 2, len(pool), 20} {
					for s, empty := range specs {
						var reasons []string
						switch {
						case len(rs) == 0:
							reasons = []string{empty}
						case len(inWindow) == 0:
							newest, _ := newestOf(rs)
							reasons = []string{windowNote(w, newest)}
						case len(matching) == 0:
							reasons = []string{"every version left is marked; newest is " + described[inWindow[0].Version] + "; drop --unmarked to see them"}
						}
						a := cliArgs{limit: limit, window: w, unmarked: unmarked}
						saved := slices.Clone(rs)
						got, why := listing(a, answer{spec: s, releases: rs, found: true}, now)
						if !slices.Equal(rs, saved) {
							t.Fatalf("listing changed %v to %v", saved, rs)
						}
						if got.Registry != s.Registry || got.Name != s.Name || !slices.Equal(why, reasons) {
							t.Fatalf("listing(%+v, %s %v) = %+v, %q; want the reasons %q", a, s, rs, got, why, reasons)
						}
						shown := len(got.Releases)
						if shown+got.More != len(matching) || !slices.Equal(got.Releases, matching[:shown]) || limit > 0 && shown > limit || got.More > 0 && shown != limit {
							t.Fatalf("listing(%+v, %s %v) = %+v, want the first %d of %v", a, s, rs, got, limit, matching)
						}
					}
				}
			}
		}
	}
}

// Versions published at the same instant come by version string, descending,
// so that 1.9 is before 1.10, in whatever order the registry has them.
func TestListingOrdersVersionsOfOneInstantByTheirText(t *testing.T) {
	want := []release.Release{ago("0.1", time.Hour), ago("v1", day), ago("1.9", day), ago("1.10", day), ago("1.1", day), ago("9.0", 2*day)}
	orders := [][]release.Release{nil}
	for _, r := range want {
		var next [][]release.Release
		for _, order := range orders {
			for i := range len(order) + 1 {
				next = append(next, slices.Insert(slices.Clone(order), i, r))
			}
		}
		orders = next
	}
	for _, rs := range orders {
		got, why := listing(cliArgs{}, answer{spec: spec.Spec{Registry: "npm", Name: "foo"}, releases: rs, found: true}, now)
		if !reflect.DeepEqual(got, release.Listing{Registry: "npm", Name: "foo", Releases: want}) || why != nil {
			t.Fatalf("listing(%v) = %+v, %q; want %v", rs, got, why, want)
		}
	}
}

// A list shows the versions inside the window, without the marked ones when
// those are not wanted, newest first, up to the limit. What was cut is
// counted, in the document or on stderr next to a table, and an empty result
// always has its reason on stderr: the registry had nothing, the window
// dropped everything, or what it left is marked.
func TestListOutcomeShowsTheNewestThatMatchAndExplainsTheRest(t *testing.T) {
	for _, rs := range lists() {
		for _, w := range windows {
			for _, unmarked := range []bool{false, true} {
				var inWindow, want []string
				// pool is newest first, so what is taken from it is too.
				for _, r := range pool {
					if !slices.Contains(rs, r) || !inside(w, r) {
						continue
					}
					inWindow = append(inWindow, r.Version)
					if !unmarked || !r.Yanked && !r.Deprecated && !r.Prerelease {
						want = append(want, r.Version)
					}
				}
				for _, limit := range []int{0, 1, 2, 20} {
					shown := want
					if limit > 0 && len(want) > limit {
						shown = want[:limit]
					}
					cut := len(want) - len(shown)
					var reasons []string
					switch {
					case len(rs) == 0:
						reasons = []string{"no versions with a publish date"}
					case len(inWindow) == 0:
						newest, _ := newestOf(rs)
						reasons = []string{windowNote(w, newest)}
					case len(want) == 0:
						reasons = []string{"every version left is marked; newest is " + described[inWindow[0]]}
					}
					a := cliArgs{limit: limit, window: w, unmarked: unmarked}
					r := answer{spec: spec.Spec{Registry: "npm", Name: "foo"}, releases: rs, found: true}
					saved := slices.Clone(rs)
					table := listOutcome(a, r, now, false)
					a.asJSON = true
					document := listOutcome(a, r, now, false)
					if !slices.Equal(rs, saved) {
						t.Fatalf("listOutcome changed %v to %v", saved, rs)
					}
					if got := rowsIn(table.stdout); !slices.Equal(got, shown) || table.code != 0 {
						t.Fatalf("%v, %+v: table has %q, exit %d; want %q", rs, a, got, table.code, shown)
					}
					if got, more := versionsIn(t, document.stdout); !slices.Equal(got, shown) || more != cut || document.code != 0 {
						t.Fatalf("%v, %+v: document has %q and %d more, exit %d; want %q and %d", rs, a, got, more, document.code, shown, cut)
					}
					says := func(got, want []string) bool {
						return slices.EqualFunc(got, want, func(got, want string) bool { return want != "" && strings.HasPrefix(got, want) })
					}
					if !says(document.stderr, reasons) {
						t.Fatalf("%v, %+v: document comes with %q, want %q", rs, a, document.stderr, reasons)
					}
					if cut > 0 {
						reasons = append(reasons, fmt.Sprintf("%d more version", cut))
					}
					if !says(table.stderr, reasons) {
						t.Fatalf("%v, %+v: table comes with %q, want %q", rs, a, table.stderr, reasons)
					}
				}
			}
		}
	}
}

// missingSpecs are what may not be found, with how a missing package reads
// without a token and with one.
var missingSpecs = []struct {
	s                spec.Spec
	noToken, byToken string
}{
	{spec.Spec{Registry: "pypi", Name: "foo"},
		"package not found on pypi (or not visible yet); check the name", "package not found on pypi (or not visible yet); check the name"},
	{spec.Spec{Registry: "npm", Name: "@types/node"},
		"package not found on npm (or not visible yet); check the name", "package not found on npm (or not visible yet); check the name"},
	{spec.Spec{Registry: "github-releases", Name: "iwamot/pkgwhen"},
		"repository not found on github (or private; set GITHUB_TOKEN or run `gh auth login`)", "repository not found on github (or private, and the token cannot see it)"},
}

// noPackage is the line for a package that is missing.
func noPackage(s spec.Spec, haveToken bool) string {
	for _, m := range missingSpecs {
		if m.s.Registry == s.Registry && haveToken {
			return s.String() + ": " + m.byToken
		} else if m.s.Registry == s.Registry {
			return s.String() + ": " + m.noToken
		}
	}
	return ""
}

// noVersion is the line for a version that is missing from others.
func noVersion(s spec.Spec, others []release.Release, archived bool) string {
	line := s.String() + ": version not found"
	if newest, ok := newestOf(others); ok {
		line += "; latest is " + described[newest.Version]
	}
	if archived {
		return line + "; project is archived and cannot publish new versions until unarchived"
	}
	return line + "; run `pkgwhen " + s.Registry + ":" + s.Name + "` to see the versions that exist"
}

// eachMissing calls check with everything that can be known about a version
// or a package that is missing.
func eachMissing(check func(s spec.Spec, others []release.Release, haveToken, archived bool)) {
	for _, m := range missingSpecs {
		s := m.s
		s.Version = "1.2.3"
		for _, others := range lists() {
			for _, haveToken := range []bool{false, true} {
				for _, archived := range []bool{false, true} {
					check(s, others, haveToken, archived)
				}
			}
		}
	}
}

// A missing version comes with the latest that exists, and with where to see
// the rest or, for an archived project, that waiting is no use. A missing
// package comes with what to check.
func TestNotFoundSaysWhatToDoNext(t *testing.T) {
	eachMissing(func(s spec.Spec, others []release.Release, haveToken, archived bool) {
		if got, want := notFound(s, lookupNoVersion, others, now, haveToken, archived), noVersion(s, others, archived); got != want {
			t.Fatalf("notFound(%s, no version) = %q, want %q", s, got, want)
		}
		if got, want := notFound(s, lookupNoPackage, others, now, haveToken, archived), noPackage(s, haveToken); got != want {
			t.Fatalf("notFound(%s, no package) = %q, want %q", s, got, want)
		}
	})
}

// What is not found leaves stdout empty and one line on stderr, with exit 1
// for a version and exit 4 for a package.
func TestOneOutcomeTellsAMissingVersionFromAMissingPackage(t *testing.T) {
	eachMissing(func(s spec.Spec, others []release.Release, haveToken, archived bool) {
		for _, asJSON := range []bool{false, true} {
			want := outcome{stderr: []string{noVersion(s, others, archived)}, code: 1}
			if got := oneOutcome(versionAnswer{spec: s, kind: lookupNoVersion, others: others, archived: archived}, asJSON, now, haveToken); !reflect.DeepEqual(got, want) {
				t.Fatalf("oneOutcome(%s) = %+v, want %+v", s, got, want)
			}
			want = outcome{stderr: []string{noPackage(s, haveToken)}, code: 4}
			if got := oneOutcome(versionAnswer{spec: s, kind: lookupNoPackage, others: others, archived: archived}, asJSON, now, haveToken); !reflect.DeepEqual(got, want) {
				t.Fatalf("oneOutcome(%s) = %+v, want %+v", s, got, want)
			}
		}
	})
}

// A list of a package that is missing leaves stdout empty and exits 4,
// whatever was asked of the list.
func TestListOutcomeOfAMissingPackage(t *testing.T) {
	for _, m := range missingSpecs {
		for _, w := range windows {
			for _, haveToken := range []bool{false, true} {
				for _, flag := range []bool{false, true} {
					a := cliArgs{window: w, limit: 20, asJSON: flag, unmarked: !flag}
					want := outcome{stderr: []string{noPackage(m.s, haveToken)}, code: 4}
					if got := listOutcome(a, answer{spec: m.s}, now, haveToken); !reflect.DeepEqual(got, want) {
						t.Fatalf("listOutcome(%+v) = %+v, want %+v", a, got, want)
					}
				}
			}
		}
	}
}

// A version that is found is all of stdout, as a line or as a document that
// holds it alone, with nothing on stderr.
func TestOneOutcomePrintsTheVersionFound(t *testing.T) {
	for _, r := range pool {
		s := spec.Spec{Registry: "npm", Name: "foo", Version: r.Version}
		line := oneOutcome(versionAnswer{spec: s, release: r}, false, now, false)
		if line.stderr != nil || line.code != 0 || strings.Count(line.stdout, "\n") != 1 || !strings.HasPrefix(line.stdout, r.Version+"  ") {
			t.Errorf("oneOutcome(%v) = %+v", r, line)
		}
		document := oneOutcome(versionAnswer{spec: s, release: r}, true, now, false)
		if got, more := versionsIn(t, document.stdout); !slices.Equal(got, []string{r.Version}) || more != 0 || document.stderr != nil || document.code != 0 {
			t.Errorf("oneOutcome(%v) as JSON = %+v", r, document)
		}
	}
}

// A registry that gives no answer leaves stdout empty and exits 3, with one
// line on stderr that names the version asked for and says why, whatever form
// was asked for.
func TestOneOutcomeOfARegistryThatFails(t *testing.T) {
	for _, m := range missingSpecs {
		s := m.s
		s.Version = "1.2.3"
		for _, reason := range []string{"rate limited for 12m", "HTTP 503; the registry is failing, retry later"} {
			for _, asJSON := range []bool{false, true} {
				for _, haveToken := range []bool{false, true} {
					want := outcome{stderr: []string{s.String() + ": " + reason}, code: 3}
					if got := oneOutcome(versionAnswer{spec: s, err: errors.New(reason)}, asJSON, now, haveToken); !reflect.DeepEqual(got, want) {
						t.Errorf("oneOutcome(%s) = %+v, want %+v", s, got, want)
					}
				}
			}
		}
	}
}

// answers are what the registries may say about a package, with a name that
// tells them apart.
func answers() []answer {
	named := func(registry, name string, rs []release.Release) answer {
		return answer{spec: spec.Spec{Registry: registry, Name: name}, releases: rs, found: true}
	}
	return []answer{
		named("npm", "@a/several", pool),
		named("pypi", "one", pool[:1]),
		named("github-releases", "o/empty", nil),
		{spec: spec.Spec{Registry: "pypi", Name: "missing"}},
		{spec: spec.Spec{Registry: "npm", Name: "unreachable"}, err: errors.New("npm is failing; retry later")},
	}
}

// A failure is worded with the package it is about, and an answer, even one
// with no versions, is none.
func TestFailureTellsWhatToFixFromWhatToRetry(t *testing.T) {
	for _, r := range answers() {
		for _, haveToken := range []bool{false, true} {
			line, code := failure(r, now, haveToken)
			want, wantCode := "", 0
			switch r.spec.Name {
			case "missing":
				want, wantCode = noPackage(r.spec, haveToken), 4
			case "unreachable":
				want, wantCode = "npm:unreachable: npm is failing; retry later", 3
			}
			if line != want || code != wantCode {
				t.Errorf("failure(%v) = %q, %d; want %q, %d", r.spec, line, code, want, wantCode)
			}
		}
	}
}

// Of every two or three packages, each shows what it shows alone, in the
// order given: the same rows behind its name, the same object in the
// packages array, and the same reasons on stderr behind its name. When any
// of them fails there is nothing on stdout and every failure on stderr, and
// one that is missing decides the exit code.
func TestListsOutcomeShowsEachAsAlone(t *testing.T) {
	all := answers()
	var groups [][]answer
	for _, a := range all {
		for _, b := range all {
			groups = append(groups, []answer{a, b})
			for _, c := range all {
				groups = append(groups, []answer{a, b, c})
			}
		}
	}
	for _, rs := range groups {
		for _, w := range windows {
			for _, unmarked := range []bool{false, true} {
				for _, limit := range []int{0, 1, 20} {
					a := cliArgs{window: w, unmarked: unmarked, limit: limit}
					asJSON := a
					asJSON.asJSON = true
					table, document := listsOutcome(a, rs, now, false), listsOutcome(asJSON, rs, now, false)

					var rows, reasons, failures []string
					var packages []any
					code, cut := 0, 0
					for _, r := range rs {
						alone, one := listOutcome(a, r, now, false), listOutcome(asJSON, r, now, false)
						if alone.code != 0 {
							failures = append(failures, alone.stderr...)
							code = max(code, alone.code)
							continue
						}
						for _, line := range strings.Split(strings.TrimSuffix(alone.stdout, "\n"), "\n")[1:] {
							rows = append(rows, strings.Join(append([]string{r.spec.String()}, strings.Fields(line)...), " "))
						}
						for _, reason := range one.stderr {
							reasons = append(reasons, r.spec.String()+": "+reason)
						}
						if len(alone.stderr) > len(one.stderr) {
							cut++
						}
						var d any
						if err := json.Unmarshal([]byte(one.stdout), &d); err != nil {
							t.Fatal(err)
						}
						packages = append(packages, d)
					}
					if code != 0 {
						want := outcome{stderr: failures, code: code}
						if !reflect.DeepEqual(table, want) || !reflect.DeepEqual(document, want) {
							t.Fatalf("%v: %+v and %+v, want %+v", rs, table, document, want)
						}
						continue
					}
					var got struct{ Packages []any }
					if err := json.Unmarshal([]byte(document.stdout), &got); err != nil || !reflect.DeepEqual(got.Packages, packages) || !slices.Equal(document.stderr, reasons) || document.code != 0 {
						t.Fatalf("%v, %+v: %+v, want %v and %q", rs, asJSON, document, packages, reasons)
					}
					if cut > 0 {
						reasons = append(reasons, release.MoreOfSeveral(cut))
					}
					var shown []string
					for _, line := range strings.Split(strings.TrimSuffix(table.stdout, "\n"), "\n")[1:] {
						shown = append(shown, strings.Join(strings.Fields(line), " "))
					}
					if !slices.Equal(shown, rows) || !slices.Equal(table.stderr, reasons) || table.code != 0 {
						t.Fatalf("%v, %+v: %+v, want %q and %q", rs, a, table, rows, reasons)
					}
				}
			}
		}
	}
}

// The packages array and the PACKAGE column are there only when the call
// names more than one package, the same one twice included.
func TestOutcomeOfHoldsSeveralPackagesOnlyWhenSeveralAreNamed(t *testing.T) {
	var found []answer
	for _, r := range answers() {
		if r.found {
			found = append(found, r)
		}
	}
	groups := [][]answer{}
	for _, a := range found {
		groups = append(groups, []answer{a})
		for _, b := range found {
			groups = append(groups, []answer{a, b})
			for _, c := range found {
				groups = append(groups, []answer{a, b, c})
			}
		}
	}
	for _, rs := range groups {
		for _, limit := range []int{0, 1, 20} {
			table := outcomeOf(cliArgs{limit: limit}, rs, now, false)
			if table.code != 0 || strings.HasPrefix(table.stdout, "PACKAGE ") != (len(rs) > 1) {
				t.Errorf("%d packages: table is %+v", len(rs), table)
			}
			document := outcomeOf(cliArgs{limit: limit, asJSON: true}, rs, now, false)
			var got struct {
				Name     string
				Packages []struct{ Name string }
			}
			if err := json.Unmarshal([]byte(document.stdout), &got); err != nil || document.code != 0 {
				t.Fatalf("%d packages: document is %+v, %v", len(rs), document, err)
			}
			var names, want []string
			for _, p := range got.Packages {
				names = append(names, p.Name)
			}
			alone := rs[0].spec.Name
			if len(rs) > 1 {
				alone = ""
				for _, r := range rs {
					want = append(want, r.spec.Name)
				}
			}
			if got.Name != alone || !slices.Equal(names, want) {
				t.Errorf("%d packages: document names %q and %q, want %q and %q", len(rs), got.Name, names, alone, want)
			}
		}
	}
}

// A token is for GitHub alone, wherever it stands among the packages.
func TestNeedsTokenOnlyForGitHub(t *testing.T) {
	groups := [][]spec.Spec{nil}
	for from := 0; len(groups[from]) < 3; from++ {
		for _, m := range missingSpecs {
			groups = append(groups, append(slices.Clone(groups[from]), m.s))
		}
	}
	for _, specs := range groups {
		want := false
		for _, s := range specs {
			want = want || strings.HasPrefix(s.String(), "github-releases:")
		}
		if got := needsToken(specs); got != want {
			t.Errorf("needsToken(%v) = %v", specs, got)
		}
	}
}
