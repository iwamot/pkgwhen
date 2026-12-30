package main

import (
	"errors"
	"reflect"
	"runtime/debug"
	"slices"
	"testing"
	"time"

	"github.com/iwamot/pkgwhen/internal/release"
	"github.com/iwamot/pkgwhen/internal/spec"
)

const day = 24 * time.Hour

var (
	six      = spec.Spec{Registry: "pypi", Name: "six"}
	six116   = spec.Spec{Registry: "pypi", Name: "six", Version: "1.16"}
	leftPad  = spec.Spec{Registry: "npm", Name: "left-pad"}
	types22  = spec.Spec{Registry: "npm", Name: "@types/node", Version: "22.0.0"}
	cli      = spec.Spec{Registry: "github-releases", Name: "cli/cli"}
	cli2     = spec.Spec{Registry: "github-releases", Name: "cli/cli", Version: "2.0.0"}
	minAge1d = release.Window{MinAge: day, MinAgeSet: true, MinAgeText: "1d"}
	since2w  = release.Window{Since: 14 * day, SinceSet: true, SinceText: "2w"}
)

func TestDeadOptionsError(t *testing.T) {
	for _, tt := range []struct{ names []string }{
		{nil},
		{[]string{}},
	} {
		if got := deadOptionsError(tt.names); got != nil {
			t.Errorf("deadOptionsError(%q) = %v", tt.names, got)
		}
	}
}

func TestDeadOptionsErrorRefuses(t *testing.T) {
	for _, tt := range []struct {
		names []string
		want  string
	}{
		{[]string{"-n"}, "-n does not apply with @VERSION; drop the flag or the @VERSION"},
		{[]string{"--min-age", "--all"}, "--min-age and --all do not apply with @VERSION; drop them or the @VERSION"},
		{
			[]string{"--min-age", "--since", "--unmarked", "-n", "--all"},
			"--min-age, --since, --unmarked, -n and --all do not apply with @VERSION; drop them or the @VERSION",
		},
	} {
		if got := deadOptionsError(tt.names); got == nil || got.Error() != tt.want {
			t.Errorf("deadOptionsError(%q) = %v, want %q", tt.names, got, tt.want)
		}
	}
}

func TestParseArgs(t *testing.T) {
	for _, tt := range []struct {
		argv []string
		want cliArgs
	}{
		{[]string{"pypi:six"}, cliArgs{limit: 20, specs: []spec.Spec{six}}},
		{[]string{"--json", "pypi:six@1.16"}, cliArgs{limit: 20, asJSON: true, specs: []spec.Spec{six116}}},
		{
			[]string{"pypi:six", "npm:left-pad", "--min-age", "1d", "--unmarked", "-n", "1"},
			cliArgs{limit: 1, window: minAge1d, unmarked: true, specs: []spec.Spec{six, leftPad}},
		},
		// What cannot be answered for a package is no matter without one.
		{[]string{"--help", "-n", "1", "--all"}, cliArgs{showHelp: true}},
	} {
		if got, err := parseArgs(tt.argv); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("parseArgs(%q) = %+v, %v; want %+v", tt.argv, got, err, tt.want)
		}
	}
}

func TestParseArgsRefuses(t *testing.T) {
	for _, tt := range []struct {
		argv []string
		want string
	}{
		{nil, "no package given; want REGISTRY:NAME[@VERSION]"},
		{[]string{"--bogus", "pypi:six"}, "unknown flag \"--bogus\"; run `pkgwhen --help` for the options"},
		{[]string{"pypi:six@1.16", "--all"}, "--all does not apply with @VERSION; drop the flag or the @VERSION"},
		// An argument that cannot be read goes before what the rest adds up to.
		{[]string{"pypi:six@1.16", "--all", "-n", "0"}, `-n needs a positive integer, got "0"`},
	} {
		if got, err := parseArgs(tt.argv); !reflect.DeepEqual(got, cliArgs{}) || err == nil || err.Error() != tt.want {
			t.Errorf("parseArgs(%q) = %+v, %v; want %q", tt.argv, got, err, tt.want)
		}
	}
}

func TestReadArgs(t *testing.T) {
	for _, tt := range []struct {
		argv []string
		want typed
	}{
		{nil, typed{cliArgs: cliArgs{limit: 20}}},
		{[]string{"-h"}, typed{cliArgs: cliArgs{limit: 20, showHelp: true}}},
		{[]string{"--help"}, typed{cliArgs: cliArgs{limit: 20, showHelp: true}}},
		{[]string{"-v"}, typed{cliArgs: cliArgs{limit: 20, showVersion: true}}},
		{[]string{"--version"}, typed{cliArgs: cliArgs{limit: 20, showVersion: true}}},
		{[]string{"--instructions"}, typed{cliArgs: cliArgs{limit: 20, showInstructions: true}}},
		{[]string{"--json"}, typed{cliArgs: cliArgs{limit: 20, asJSON: true}}},
		{[]string{"--unmarked"}, typed{cliArgs: cliArgs{limit: 20, unmarked: true}}},
		{[]string{"--all"}, typed{allGiven: true}},
		{[]string{"-n", "20"}, typed{cliArgs: cliArgs{limit: 20}, limitGiven: true}},
		{[]string{"--min-age", "1d"}, typed{cliArgs: cliArgs{limit: 20, window: minAge1d}}},
		{[]string{"--since", "2w"}, typed{cliArgs: cliArgs{limit: 20, window: since2w}}},
		// Options before, between, and after the packages, which stay in order.
		{
			[]string{"--json", "npm:left-pad", "--since", "2w", "pypi:six@1.16", "github-releases:cli/cli", "-n", "5", "npm:left-pad"},
			typed{cliArgs: cliArgs{limit: 5, asJSON: true, window: since2w, specs: []spec.Spec{leftPad, six116, cli, leftPad}}, limitGiven: true},
		},
		// Of an option given twice the later one counts.
		{[]string{"-n", "5", "--all", "-n", "3"}, typed{cliArgs: cliArgs{limit: 3}, limitGiven: true, allGiven: true}},
		{[]string{"--min-age", "36h", "--min-age", "1d"}, typed{cliArgs: cliArgs{limit: 20, window: minAge1d}}},
	} {
		if got, err := readArgs(tt.argv); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("readArgs(%q) = %+v, %v; want %+v", tt.argv, got, err, tt.want)
		}
	}
}

func TestReadArgsRefuses(t *testing.T) {
	for _, tt := range []struct {
		argv []string
		want string
	}{
		{[]string{"-n"}, "-n needs a value"},
		{[]string{"pypi:six", "--min-age"}, "--min-age needs a value"},
		{[]string{"--since"}, "--since needs a value"},
		{[]string{"--since", "--all"}, `--since: "--all": unknown unit "l"; use h, d, or w`},
		{[]string{"-n", "pypi:six"}, `-n needs a positive integer, got "pypi:six"`},
		{[]string{"-"}, "unknown flag \"-\"; run `pkgwhen --help` for the options"},
		{[]string{"--"}, "unknown flag \"--\"; run `pkgwhen --help` for the options"},
		{[]string{"-n5"}, "unknown flag \"-n5\"; run `pkgwhen --help` for the options"},
		{[]string{"--since=1d"}, "unknown flag \"--since=1d\"; run `pkgwhen --help` for the options"},
		{[]string{"--JSON"}, "unknown flag \"--JSON\"; run `pkgwhen --help` for the options"},
		{[]string{"six"}, `"six": want REGISTRY:NAME[@VERSION], where REGISTRY is pypi, npm, github-releases`},
		{[]string{""}, `"": want REGISTRY:NAME[@VERSION], where REGISTRY is pypi, npm, github-releases`},
		// The first that cannot be read is the one named.
		{[]string{"--help", "cargo:serde", "--bogus"}, `unknown registry "cargo": want pypi, npm, github-releases`},
	} {
		if got, err := readArgs(tt.argv); !reflect.DeepEqual(got, typed{}) || err == nil || err.Error() != tt.want {
			t.Errorf("readArgs(%q) = %+v, %v; want %q", tt.argv, got, err, tt.want)
		}
	}
}

func TestWithValue(t *testing.T) {
	for _, tt := range []struct {
		before        typed
		option, value string
		want          typed
	}{
		{typed{}, "-n", "1", typed{cliArgs: cliArgs{limit: 1}, limitGiven: true}},
		{typed{cliArgs: cliArgs{asJSON: true, specs: []spec.Spec{six}}, allGiven: true}, "-n", "007", typed{cliArgs: cliArgs{limit: 7, asJSON: true, specs: []spec.Spec{six}}, limitGiven: true, allGiven: true}},
		{typed{}, "--min-age", "1d", typed{cliArgs: cliArgs{window: minAge1d}}},
		{typed{}, "--since", "2w", typed{cliArgs: cliArgs{window: since2w}}},
		{typed{}, "--since", "0h", typed{cliArgs: cliArgs{window: release.Window{SinceSet: true, SinceText: "0h"}}}},
		{
			typed{cliArgs: cliArgs{window: minAge1d}}, "--since", "336h",
			typed{cliArgs: cliArgs{window: release.Window{MinAge: day, MinAgeSet: true, MinAgeText: "1d", Since: 14 * day, SinceSet: true, SinceText: "336h"}}},
		},
	} {
		if got, err := withValue(tt.before, tt.option, tt.value); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("withValue(%+v, %q, %q) = %+v, %v; want %+v", tt.before, tt.option, tt.value, got, err, tt.want)
		}
	}
}

func TestWithValueRefuses(t *testing.T) {
	for _, tt := range []struct {
		before              typed
		option, value, want string
	}{
		{typed{}, "-n", "0", `-n needs a positive integer, got "0"`},
		{typed{}, "-n", "-1", `-n needs a positive integer, got "-1"`},
		{typed{}, "-n", "1.5", `-n needs a positive integer, got "1.5"`},
		{typed{}, "-n", "", `-n needs a positive integer, got ""`},
		{typed{}, "-n", "9223372036854775808", `-n needs a positive integer, got "9223372036854775808"`},
		{typed{}, "--min-age", "1m", `--min-age: "1m": m could mean minutes or months; use h, d, or w`},
		{typed{}, "--since", "1", `--since: "1": want a count and a unit, such as 36h, 1d, or 2w`},
	} {
		if got, err := withValue(tt.before, tt.option, tt.value); !reflect.DeepEqual(got, typed{}) || err == nil || err.Error() != tt.want {
			t.Errorf("withValue(%q, %q) = %+v, %v; want %q", tt.option, tt.value, got, err, tt.want)
		}
	}
}

func TestContradiction(t *testing.T) {
	for _, tt := range []struct{ typed typed }{
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six}}}},
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six, six}}, limitGiven: true}},
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six116}, asJSON: true}}},
		// Edges that are equal still name a moment.
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six}, window: release.Window{MinAge: day, MinAgeSet: true, Since: day, SinceSet: true}}}},
		// Only what asks about pkgwhen itself does without a package.
		{typed{cliArgs: cliArgs{showHelp: true, window: release.Window{MinAge: day, MinAgeSet: true, SinceSet: true}}, limitGiven: true, allGiven: true}},
		{typed{cliArgs: cliArgs{showVersion: true}}},
		{typed{cliArgs: cliArgs{showInstructions: true}}},
	} {
		if got := contradiction(tt.typed); got != nil {
			t.Errorf("contradiction(%+v) = %v", tt.typed, got)
		}
	}
}

func TestContradictionRefuses(t *testing.T) {
	for _, tt := range []struct {
		typed typed
		want  string
	}{
		{typed{cliArgs: cliArgs{asJSON: true}, allGiven: true}, "no package given; want REGISTRY:NAME[@VERSION]"},
		{typed{cliArgs: cliArgs{specs: []spec.Spec{leftPad, types22}}}, "npm:@types/node@22.0.0: @VERSION takes one package per call; drop the @VERSION or ask for it on its own"},
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six116, cli2}, unmarked: true}}, "pypi:six@1.16: @VERSION takes one package per call; drop the @VERSION or ask for it on its own"},
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six116}, window: minAge1d}, limitGiven: true}, "--min-age and -n do not apply with @VERSION; drop them or the @VERSION"},
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six116}}, limitGiven: true, allGiven: true}, "-n and --all do not apply with @VERSION; drop them or the @VERSION"},
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six}}, limitGiven: true, allGiven: true}, "-n and --all contradict each other; drop one"},
		{
			typed{cliArgs: cliArgs{specs: []spec.Spec{six, leftPad}, window: release.Window{MinAge: day, MinAgeSet: true, MinAgeText: "24h", Since: day - 1, SinceSet: true, SinceText: "23h"}}},
			"--min-age 24h is longer than --since 23h; nothing can match",
		},
		// It is no use to ask pkgwhen about itself then.
		{typed{cliArgs: cliArgs{specs: []spec.Spec{six}, showHelp: true}, limitGiven: true, allGiven: true}, "-n and --all contradict each other; drop one"},
	} {
		if got := contradiction(tt.typed); got == nil || got.Error() != tt.want {
			t.Errorf("contradiction(%+v) = %v, want %q", tt.typed, got, tt.want)
		}
	}
}

func TestDeadOptions(t *testing.T) {
	for _, tt := range []struct {
		typed typed
		want  []string
	}{
		{typed{}, nil},
		{typed{cliArgs: cliArgs{limit: 20, asJSON: true, showHelp: true}}, nil},
		{typed{cliArgs: cliArgs{window: release.Window{MinAgeSet: true}}}, []string{"--min-age"}},
		{typed{cliArgs: cliArgs{window: release.Window{SinceSet: true}}}, []string{"--since"}},
		{typed{cliArgs: cliArgs{unmarked: true}}, []string{"--unmarked"}},
		{typed{limitGiven: true}, []string{"-n"}},
		{typed{allGiven: true}, []string{"--all"}},
		{
			typed{cliArgs: cliArgs{unmarked: true, window: release.Window{MinAgeSet: true, SinceSet: true}}, limitGiven: true, allGiven: true},
			[]string{"--min-age", "--since", "--unmarked", "-n", "--all"},
		},
	} {
		if got := deadOptions(tt.typed); !slices.Equal(got, tt.want) {
			t.Errorf("deadOptions(%+v) = %q, want %q", tt.typed, got, tt.want)
		}
	}
}

func TestResolveVersion(t *testing.T) {
	for _, tt := range []struct {
		injected string
		info     *debug.BuildInfo
		want     string
	}{
		// What GoReleaser put in comes first.
		{"1.2.3", nil, "1.2.3"},
		{"1.2.3", &debug.BuildInfo{Main: debug.Module{Version: "v4.5.6"}}, "1.2.3"},
		{"", nil, ""},
		// What go install recorded, in the same spelling.
		{devVersion, &debug.BuildInfo{Main: debug.Module{Version: "v4.5.6"}}, "4.5.6"},
		{devVersion, &debug.BuildInfo{Main: debug.Module{Version: "4.5.6"}}, "4.5.6"},
		{devVersion, &debug.BuildInfo{Main: debug.Module{Version: "v4.5.6-preview.v2+build.v3"}}, "4.5.6-preview.v2+build.v3"},
		{devVersion, &debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20260102030405-abcdef123456"}}, "0.0.0-20260102030405-abcdef123456"},
		// go build and go run record none.
		{devVersion, nil, "0.0.0-dev"},
		{devVersion, &debug.BuildInfo{}, "0.0.0-dev"},
		{devVersion, &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "0.0.0-dev"},
	} {
		if got := resolveVersion(tt.injected, tt.info); got != tt.want {
			t.Errorf("resolveVersion(%q, %+v) = %q, want %q", tt.injected, tt.info, got, tt.want)
		}
	}
}

func TestInfoText(t *testing.T) {
	for _, tt := range []struct {
		args          cliArgs
		version, want string
	}{
		{cliArgs{}, "1.2.3", ""},
		{cliArgs{limit: 20, asJSON: true, specs: []spec.Spec{six}}, "1.2.3", ""},
		{cliArgs{showHelp: true}, "1.2.3", helpText},
		{cliArgs{showVersion: true}, "1.2.3", "1.2.3\n"},
		{cliArgs{showInstructions: true}, "1.2.3", instructionsText},
		{cliArgs{showHelp: true, showVersion: true, showInstructions: true, specs: []spec.Spec{six}}, "1.2.3", helpText},
		{cliArgs{showVersion: true, showInstructions: true}, "", "\n"},
	} {
		if got := infoText(tt.args, tt.version); got != tt.want {
			t.Errorf("infoText(%+v, %q) = %q, want %q", tt.args, tt.version, got, tt.want)
		}
	}
}

func TestMissing(t *testing.T) {
	for _, tt := range []struct {
		packageExists bool
		want          lookup
	}{
		{true, lookupNoVersion},
		{false, lookupNoPackage},
	} {
		if got := missing(tt.packageExists); got != tt.want {
			t.Errorf("missing(%v) = %v, want %v", tt.packageExists, got, tt.want)
		}
	}
}

var (
	now = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)

	hourOld   = release.Release{Version: "3.0.0", Published: time.Date(2026, 9, 8, 11, 0, 0, 0, time.UTC)}
	dayYanked = release.Release{Version: "2.0.0", Published: time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC), Yanked: true}
	monthPre  = release.Release{Version: "1.0.0rc1", Published: time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC), Prerelease: true}
	yearOld   = release.Release{Version: "0.9.0", Published: time.Date(2025, 9, 8, 12, 0, 0, 0, time.UTC)}
	taggedV   = release.Release{Version: "v2.0.0", Published: time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)}
	tagged    = release.Release{Version: "2.0.0", Published: time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)}

	all    = []release.Release{yearOld, hourOld, monthPre, dayYanked}
	marked = []release.Release{monthPre, dayYanked}

	errDown = errors.New("HTTP 503; the registry is failing, retry later")
)

func TestFromList(t *testing.T) {
	for _, tt := range []struct {
		spec          spec.Spec
		releases      []release.Release
		packageExists bool
		want          release.Release
		kind          lookup
		others        []release.Release
	}{
		{spec.Spec{Registry: "pypi", Name: "a", Version: "3.0.0"}, all, true, hourOld, lookupFound, nil},
		{spec.Spec{Registry: "npm", Name: "a", Version: "3.0.0"}, all, true, hourOld, lookupFound, nil},
		{spec.Spec{Registry: "github-releases", Name: "o/r", Version: "3.0.0"}, all, true, hourOld, lookupFound, nil},
		// Another spelling of PEP 440 is found on PyPI alone.
		{spec.Spec{Registry: "pypi", Name: "a", Version: "v3"}, all, true, hourOld, lookupFound, nil},
		{spec.Spec{Registry: "npm", Name: "a", Version: "3"}, all, true, release.Release{}, lookupNoVersion, all},
		{spec.Spec{Registry: "github-releases", Name: "o/r", Version: "3"}, all, true, release.Release{}, lookupNoVersion, all},
		// With or without the "v" on GitHub alone, the same spelling first.
		{cli2, []release.Release{taggedV}, true, taggedV, lookupFound, nil},
		{cli2, []release.Release{taggedV, tagged}, true, tagged, lookupFound, nil},
		{spec.Spec{Registry: "github-releases", Name: "o/r", Version: "v2.0.0"}, []release.Release{tagged}, true, tagged, lookupFound, nil},
		{spec.Spec{Registry: "github-releases", Name: "o/r", Version: "v2.0.0"}, []release.Release{tagged, taggedV}, true, taggedV, lookupFound, nil},
		{spec.Spec{Registry: "npm", Name: "a", Version: "v3.0.0"}, all, true, release.Release{}, lookupNoVersion, all},
		// What is missing is the version, or the package.
		{six116, nil, true, release.Release{}, lookupNoVersion, nil},
		{six116, nil, false, release.Release{}, lookupNoPackage, nil},
	} {
		if got, kind, others := fromList(tt.spec, tt.releases, tt.packageExists); got != tt.want || kind != tt.kind || !slices.Equal(others, tt.others) {
			t.Errorf("fromList(%s, %v, %v) = %v, %v, %v; want %v, %v, %v", tt.spec, tt.releases, tt.packageExists, got, kind, others, tt.want, tt.kind, tt.others)
		}
	}
}

func TestVersionIn(t *testing.T) {
	for _, tt := range []struct {
		spec                    spec.Spec
		releases                []release.Release
		archived, packageExists bool
		err                     error
		want                    versionAnswer
	}{
		{spec.Spec{Registry: "npm", Name: "a", Version: "3.0.0"}, all, false, true, nil, versionAnswer{spec: spec.Spec{Registry: "npm", Name: "a", Version: "3.0.0"}, release: hourOld}},
		{six116, all, true, true, nil, versionAnswer{spec: six116, kind: lookupNoVersion, others: all, archived: true}},
		{six116, nil, false, false, nil, versionAnswer{spec: six116, kind: lookupNoPackage}},
		// Without an answer nothing else is known.
		{six116, all, true, true, errDown, versionAnswer{spec: six116, err: errDown}},
	} {
		if got := versionIn(tt.spec, tt.releases, tt.archived, tt.packageExists, tt.err); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("versionIn(%s, %v, %v, %v, %v) = %+v, want %+v", tt.spec, tt.releases, tt.archived, tt.packageExists, tt.err, got, tt.want)
		}
	}
}

func TestVersionNotFound(t *testing.T) {
	for _, tt := range []struct {
		spec     spec.Spec
		others   []release.Release
		archived bool
		now      time.Time
		want     string
	}{
		{types22, all, false, now, "npm:@types/node@22.0.0: version not found; latest is 3.0.0, published 1h ago; run `pkgwhen npm:@types/node` to see the versions that exist"},
		{six116, marked, false, now, "pypi:six@1.16: version not found; latest is 2.0.0 (yanked), published 1d ago; run `pkgwhen pypi:six` to see the versions that exist"},
		{cli2, nil, false, now, "github-releases:cli/cli@2.0.0: version not found; run `pkgwhen github-releases:cli/cli` to see the versions that exist"},
		{six116, all, true, now, "pypi:six@1.16: version not found; latest is 3.0.0, published 1h ago; project is archived and cannot publish new versions until unarchived"},
		{six116, nil, true, now, "pypi:six@1.16: version not found; project is archived and cannot publish new versions until unarchived"},
	} {
		if got := versionNotFound(tt.spec, tt.others, tt.archived, tt.now); got != tt.want {
			t.Errorf("versionNotFound(%s, %v, %v) = %q, want %q", tt.spec, tt.others, tt.archived, got, tt.want)
		}
	}
}

func TestPackageNotFound(t *testing.T) {
	for _, tt := range []struct {
		spec      spec.Spec
		haveToken bool
		want      string
	}{
		{six, false, "pypi:six: package not found on pypi (or not visible yet); check the name"},
		{types22, true, "npm:@types/node@22.0.0: package not found on npm (or not visible yet); check the name"},
		{cli, true, "github-releases:cli/cli: repository not found on github (or private, and the token cannot see it)"},
		{cli2, false, "github-releases:cli/cli@2.0.0: repository not found on github (or private; set GITHUB_TOKEN or run `gh auth login`)"},
	} {
		if got := packageNotFound(tt.spec, tt.haveToken); got != tt.want {
			t.Errorf("packageNotFound(%s, %v) = %q, want %q", tt.spec, tt.haveToken, got, tt.want)
		}
	}
}

func TestNotes(t *testing.T) {
	for _, tt := range []struct {
		registry string
		all      []release.Release
		now      time.Time
		window   release.Window
		want     []string
	}{
		{"pypi", all, now, release.Window{}, nil},
		{"pypi", all, now, minAge1d, nil},
		{"npm", []release.Release{hourOld}, now, minAge1d, []string{"no version is older than 1d; newest is 3.0.0, published 1h ago"}},
		{"npm", []release.Release{yearOld}, now, since2w, []string{"no version published in the last 2w; latest is 0.9.0, published 365d ago"}},
		// The window is not blamed for a list that was empty to begin with.
		{"npm", nil, now, minAge1d, []string{"no versions with a publish date"}},
		{"github-releases", nil, now, since2w, []string{"no releases published (the repository may have tags but no releases)"}},
	} {
		if got := notes(tt.registry, tt.all, tt.now, tt.window); !slices.Equal(got, tt.want) {
			t.Errorf("notes(%q, %v, %+v) = %q, want %q", tt.registry, tt.all, tt.window, got, tt.want)
		}
	}
}

func TestFailure(t *testing.T) {
	for _, tt := range []struct {
		answer    answer
		haveToken bool
		line      string
		code      int
	}{
		{answer{spec: six, releases: all, found: true}, false, "", 0},
		{answer{spec: six, found: true}, false, "", 0},
		{answer{spec: six}, false, "pypi:six: package not found on pypi (or not visible yet); check the name", 4},
		{answer{spec: cli}, true, "github-releases:cli/cli: repository not found on github (or private, and the token cannot see it)", 4},
		{answer{spec: types22, err: errDown}, false, "npm:@types/node@22.0.0: HTTP 503; the registry is failing, retry later", 3},
		{answer{spec: six, found: true, err: errDown}, false, "pypi:six: HTTP 503; the registry is failing, retry later", 3},
	} {
		if line, code := failure(tt.answer, tt.haveToken); line != tt.line || code != tt.code {
			t.Errorf("failure(%+v, %v) = %q, %d; want %q, %d", tt.answer, tt.haveToken, line, code, tt.line, tt.code)
		}
	}
}

func TestFailures(t *testing.T) {
	for _, tt := range []struct {
		answers   []answer
		haveToken bool
		lines     []string
		code      int
	}{
		{nil, false, nil, 0},
		{[]answer{{spec: six, found: true}, {spec: cli, releases: all, found: true}}, false, nil, 0},
		{[]answer{{spec: six, err: errDown}, {spec: leftPad, found: true}}, false, []string{"pypi:six: HTTP 503; the registry is failing, retry later"}, 3},
		// All are named in the order given, and a missing one decides the code.
		{
			[]answer{{spec: leftPad}, {spec: six, err: errDown}, {spec: cli}}, true,
			[]string{
				"npm:left-pad: package not found on npm (or not visible yet); check the name",
				"pypi:six: HTTP 503; the registry is failing, retry later",
				"github-releases:cli/cli: repository not found on github (or private, and the token cannot see it)",
			},
			4,
		},
	} {
		if lines, code := failures(tt.answers, tt.haveToken); !slices.Equal(lines, tt.lines) || code != tt.code {
			t.Errorf("failures(%+v, %v) = %q, %d; want %q, %d", tt.answers, tt.haveToken, lines, code, tt.lines, tt.code)
		}
	}
}

// What is written on stdout, and nothing on any exit code but 0.
func TestOneOutcome(t *testing.T) {
	for _, tt := range []struct {
		answer    versionAnswer
		asJSON    bool
		now       time.Time
		haveToken bool
		want      outcome
	}{
		{versionAnswer{spec: six116, release: dayYanked}, false, now, false, outcome{stdout: "2.0.0  2026-09-07T12:00:00Z  1d  yanked\n"}},
		{versionAnswer{spec: types22, release: hourOld}, true, now, false, outcome{stdout: `{
  "registry": "npm",
  "name": "@types/node",
  "versions": [
    {
      "version": "3.0.0",
      "published": "2026-09-08T11:00:00Z",
      "age_seconds": 3600,
      "yanked": false,
      "deprecated": false,
      "prerelease": false
    }
  ],
  "more": 0
}
`}},
		{
			versionAnswer{spec: six116, kind: lookupNoVersion, others: all, archived: true}, true, now, false,
			outcome{stderr: []string{"pypi:six@1.16: version not found; latest is 3.0.0, published 1h ago; project is archived and cannot publish new versions until unarchived"}, code: 1},
		},
		{
			versionAnswer{spec: cli2, kind: lookupNoPackage}, false, now, true,
			outcome{stderr: []string{"github-releases:cli/cli@2.0.0: repository not found on github (or private, and the token cannot see it)"}, code: 4},
		},
		{versionAnswer{spec: six116, err: errDown}, false, now, false, outcome{stderr: []string{"pypi:six@1.16: HTTP 503; the registry is failing, retry later"}, code: 3}},
	} {
		if got := oneOutcome(tt.answer, tt.asJSON, tt.now, tt.haveToken); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("oneOutcome(%+v, %v, %v) = %+v, want %+v", tt.answer, tt.asJSON, tt.haveToken, got, tt.want)
		}
	}
}

func TestListing(t *testing.T) {
	for _, tt := range []struct {
		args   cliArgs
		answer answer
		now    time.Time
		want   release.Listing
	}{
		{cliArgs{}, answer{spec: six, releases: all}, now, release.Listing{Registry: "pypi", Name: "six", Releases: []release.Release{hourOld, dayYanked, monthPre, yearOld}}},
		{cliArgs{limit: 3}, answer{spec: six, releases: all}, now, release.Listing{Registry: "pypi", Name: "six", Releases: []release.Release{hourOld, dayYanked, monthPre}, More: 1}},
		{cliArgs{limit: 1, window: minAge1d}, answer{spec: six, releases: all}, now, release.Listing{Registry: "pypi", Name: "six", Releases: []release.Release{dayYanked}, More: 2}},
		// The marked ones go before the count.
		{cliArgs{limit: 1, window: minAge1d, unmarked: true}, answer{spec: six, releases: all}, now, release.Listing{Registry: "pypi", Name: "six", Releases: []release.Release{yearOld}}},
		{cliArgs{limit: 20, unmarked: true}, answer{spec: cli, releases: marked}, now, release.Listing{Registry: "github-releases", Name: "cli/cli"}},
		{cliArgs{limit: 20}, answer{spec: types22}, now, release.Listing{Registry: "npm", Name: "@types/node"}},
	} {
		if got := listing(tt.args, tt.answer, tt.now); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("listing(%+v, %+v) = %+v, want %+v", tt.args, tt.answer, got, tt.want)
		}
	}
}

func TestReasons(t *testing.T) {
	for _, tt := range []struct {
		args   cliArgs
		answer answer
		now    time.Time
		want   []string
	}{
		{cliArgs{}, answer{spec: six, releases: all}, now, nil},
		{cliArgs{window: minAge1d, unmarked: true}, answer{spec: six, releases: all}, now, nil},
		{cliArgs{limit: 1}, answer{spec: six, releases: marked}, now, nil},
		// Nothing to begin with, nothing in the window, or nothing unmarked.
		{cliArgs{window: minAge1d, unmarked: true}, answer{spec: cli}, now, []string{"no releases published (the repository may have tags but no releases)"}},
		{cliArgs{window: since2w, unmarked: true}, answer{spec: six, releases: []release.Release{monthPre}}, now, []string{"no version published in the last 2w; latest is 1.0.0rc1 (pre), published 30d ago"}},
		{cliArgs{unmarked: true}, answer{spec: six, releases: marked}, now, []string{"every version left is marked; newest is 2.0.0 (yanked), published 1d ago; drop --unmarked to see them"}},
		// The unmarked one is not in the window.
		{
			cliArgs{window: since2w, unmarked: true}, answer{spec: six, releases: []release.Release{yearOld, dayYanked}}, now,
			[]string{"every version left is marked; newest is 2.0.0 (yanked), published 1d ago; drop --unmarked to see them"},
		},
	} {
		if got := reasons(tt.args, tt.answer, tt.now); !slices.Equal(got, tt.want) {
			t.Errorf("reasons(%+v, %+v) = %q, want %q", tt.args, tt.answer, got, tt.want)
		}
	}
}

func TestListOutcome(t *testing.T) {
	for _, tt := range []struct {
		args      cliArgs
		answer    answer
		now       time.Time
		haveToken bool
		want      outcome
	}{
		{
			cliArgs{limit: 20}, answer{spec: six, releases: []release.Release{yearOld, hourOld}, found: true}, now, false,
			outcome{stdout: "VERSION  PUBLISHED   AGE\n3.0.0    2026-09-08  1h\n0.9.0    2025-09-08  365d\n"},
		},
		// What was cut is said next to a table, and a field in the document.
		{
			cliArgs{limit: 1}, answer{spec: six, releases: all, found: true}, now, false,
			outcome{stdout: "VERSION  PUBLISHED   AGE\n3.0.0    2026-09-08  1h\n", stderr: []string{"3 more versions; pass -n N or --all to see them"}},
		},
		{cliArgs{limit: 1, asJSON: true}, answer{spec: six, releases: []release.Release{hourOld, yearOld}, found: true}, now, false, outcome{stdout: `{
  "registry": "pypi",
  "name": "six",
  "versions": [
    {
      "version": "3.0.0",
      "published": "2026-09-08T11:00:00Z",
      "age_seconds": 3600,
      "yanked": false,
      "deprecated": false,
      "prerelease": false
    }
  ],
  "more": 1
}
`}},
		// An empty one says why, and is no failure.
		{
			cliArgs{limit: 20}, answer{spec: cli, found: true}, now, false,
			outcome{stdout: "VERSION  PUBLISHED  AGE\n", stderr: []string{"no releases published (the repository may have tags but no releases)"}},
		},
		{
			cliArgs{limit: 20, asJSON: true, unmarked: true}, answer{spec: six, releases: marked, found: true}, now, false,
			outcome{
				stdout: "{\n  \"registry\": \"pypi\",\n  \"name\": \"six\",\n  \"versions\": [],\n  \"more\": 0\n}\n",
				stderr: []string{"every version left is marked; newest is 2.0.0 (yanked), published 1d ago; drop --unmarked to see them"},
			},
		},
		{cliArgs{limit: 20, asJSON: true}, answer{spec: six, err: errDown}, now, false, outcome{stderr: []string{"pypi:six: HTTP 503; the registry is failing, retry later"}, code: 3}},
		{cliArgs{limit: 20}, answer{spec: cli}, now, true, outcome{stderr: []string{"github-releases:cli/cli: repository not found on github (or private, and the token cannot see it)"}, code: 4}},
	} {
		if got := listOutcome(tt.args, tt.answer, tt.now, tt.haveToken); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("listOutcome(%+v, %+v, %v) = %+v, want %+v", tt.args, tt.answer, tt.haveToken, got, tt.want)
		}
	}
}

func TestListsOutcome(t *testing.T) {
	for _, tt := range []struct {
		args      cliArgs
		answers   []answer
		now       time.Time
		haveToken bool
		want      outcome
	}{
		{
			cliArgs{limit: 1},
			[]answer{{spec: leftPad, releases: all, found: true}, {spec: cli, found: true}, {spec: six, releases: []release.Release{dayYanked}, found: true}},
			now, false,
			outcome{
				stdout: "PACKAGE       VERSION  PUBLISHED   AGE\n" +
					"npm:left-pad  3.0.0    2026-09-08  1h\n" +
					"pypi:six      2.0.0    2026-09-07  1d   yanked\n",
				stderr: []string{
					"github-releases:cli/cli: no releases published (the repository may have tags but no releases)",
					"1 package has more versions; pass -n N or --all to see them",
				},
			},
		},
		{cliArgs{limit: 20}, []answer{{spec: six, releases: []release.Release{hourOld}, found: true}}, now, false, outcome{stdout: "PACKAGE   VERSION  PUBLISHED   AGE\npypi:six  3.0.0    2026-09-08  1h\n"}},
		{
			cliArgs{limit: 1, asJSON: true, window: minAge1d, unmarked: true},
			[]answer{{spec: leftPad, releases: marked, found: true}, {spec: six, releases: all, found: true}},
			now, false,
			outcome{
				stdout: `{
  "packages": [
    {
      "registry": "npm",
      "name": "left-pad",
      "versions": [],
      "more": 0
    },
    {
      "registry": "pypi",
      "name": "six",
      "versions": [
        {
          "version": "0.9.0",
          "published": "2025-09-08T12:00:00Z",
          "age_seconds": 31536000,
          "yanked": false,
          "deprecated": false,
          "prerelease": false
        }
      ],
      "more": 0
    }
  ]
}
`,
				stderr: []string{"npm:left-pad: every version left is marked; newest is 2.0.0 (yanked), published 1d ago; drop --unmarked to see them"},
			},
		},
		// One that failed leaves nothing of the others.
		{
			cliArgs{limit: 1},
			[]answer{{spec: leftPad, err: errDown}, {spec: six, releases: all, found: true}, {spec: cli}},
			now, false,
			outcome{
				stderr: []string{
					"npm:left-pad: HTTP 503; the registry is failing, retry later",
					"github-releases:cli/cli: repository not found on github (or private; set GITHUB_TOKEN or run `gh auth login`)",
				},
				code: 4,
			},
		},
	} {
		if got := listsOutcome(tt.args, tt.answers, tt.now, tt.haveToken); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("listsOutcome(%+v, %+v, %v) = %+v, want %+v", tt.args, tt.answers, tt.haveToken, got, tt.want)
		}
	}
}

func TestListings(t *testing.T) {
	for _, tt := range []struct {
		args    cliArgs
		answers []answer
		now     time.Time
		want    []release.Listing
	}{
		{cliArgs{}, nil, now, nil},
		{
			cliArgs{limit: 1}, []answer{{spec: six, releases: all}, {spec: cli}, {spec: six, releases: marked}}, now,
			[]release.Listing{
				{Registry: "pypi", Name: "six", Releases: []release.Release{hourOld}, More: 3},
				{Registry: "github-releases", Name: "cli/cli"},
				{Registry: "pypi", Name: "six", Releases: []release.Release{dayYanked}, More: 1},
			},
		},
	} {
		if got := listings(tt.args, tt.answers, tt.now); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("listings(%+v, %+v) = %+v, want %+v", tt.args, tt.answers, got, tt.want)
		}
	}
}

func TestReasonsOfEach(t *testing.T) {
	for _, tt := range []struct {
		args    cliArgs
		answers []answer
		now     time.Time
		want    []string
	}{
		{cliArgs{}, nil, now, nil},
		{cliArgs{}, []answer{{spec: six, releases: all}}, now, nil},
		{
			cliArgs{window: minAge1d}, []answer{{spec: leftPad}, {spec: six, releases: all}, {spec: cli, releases: []release.Release{hourOld}}}, now,
			[]string{"npm:left-pad: no versions with a publish date", "github-releases:cli/cli: no version is older than 1d; newest is 3.0.0, published 1h ago"},
		},
	} {
		if got := reasonsOfEach(tt.args, tt.answers, tt.now); !slices.Equal(got, tt.want) {
			t.Errorf("reasonsOfEach(%+v, %+v) = %q, want %q", tt.args, tt.answers, got, tt.want)
		}
	}
}

func TestCutShort(t *testing.T) {
	for _, tt := range []struct {
		listings []release.Listing
		want     int
	}{
		{nil, 0},
		{[]release.Listing{{}, {Releases: all}}, 0},
		{[]release.Listing{{More: 1}, {}, {More: 118}}, 2},
	} {
		if got := cutShort(tt.listings); got != tt.want {
			t.Errorf("cutShort(%+v) = %d, want %d", tt.listings, got, tt.want)
		}
	}
}

// The PACKAGE column is there only when several packages are named, the same
// one twice included.
func TestOutcomeOf(t *testing.T) {
	for _, tt := range []struct {
		args      cliArgs
		answers   []answer
		now       time.Time
		haveToken bool
		want      outcome
	}{
		{cliArgs{}, []answer{{spec: six, releases: []release.Release{hourOld}, found: true}}, now, false, outcome{stdout: "VERSION  PUBLISHED   AGE\n3.0.0    2026-09-08  1h\n"}},
		{
			cliArgs{}, []answer{{spec: six, releases: []release.Release{hourOld}, found: true}, {spec: six, releases: []release.Release{hourOld}, found: true}}, now, false,
			outcome{stdout: "PACKAGE   VERSION  PUBLISHED   AGE\npypi:six  3.0.0    2026-09-08  1h\npypi:six  3.0.0    2026-09-08  1h\n"},
		},
		{cliArgs{}, []answer{{spec: cli}}, now, true, outcome{stderr: []string{"github-releases:cli/cli: repository not found on github (or private, and the token cannot see it)"}, code: 4}},
		{cliArgs{}, nil, now, false, outcome{stdout: "PACKAGE  VERSION  PUBLISHED  AGE\n"}},
	} {
		if got := outcomeOf(tt.args, tt.answers, tt.now, tt.haveToken); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("outcomeOf(%+v, %+v, %v) = %+v, want %+v", tt.args, tt.answers, tt.haveToken, got, tt.want)
		}
	}
}

func TestSaid(t *testing.T) {
	for _, tt := range []struct {
		lines []string
		want  string
	}{
		{nil, ""},
		{[]string{"100%s"}, "pkgwhen: 100%s\n"},
		{[]string{"a", "", "b"}, "pkgwhen: a\npkgwhen: \npkgwhen: b\n"},
	} {
		if got := said(tt.lines); got != tt.want {
			t.Errorf("said(%q) = %q, want %q", tt.lines, got, tt.want)
		}
	}
}

func TestVersionAsked(t *testing.T) {
	for _, tt := range []struct {
		specs []spec.Spec
		want  spec.Spec
		ok    bool
	}{
		{nil, spec.Spec{}, false},
		{[]spec.Spec{six, leftPad}, spec.Spec{}, false},
		{[]spec.Spec{six116}, six116, true},
		{[]spec.Spec{six, types22, cli2}, types22, true},
	} {
		if got, ok := versionAsked(tt.specs); got != tt.want || ok != tt.ok {
			t.Errorf("versionAsked(%v) = %v, %v; want %v, %v", tt.specs, got, ok, tt.want, tt.ok)
		}
	}
}

func TestNeedsToken(t *testing.T) {
	for _, tt := range []struct {
		specs []spec.Spec
		want  bool
	}{
		{nil, false},
		{[]spec.Spec{six, leftPad}, false},
		{[]spec.Spec{cli2}, true},
		{[]spec.Spec{six, leftPad, cli}, true},
	} {
		if got := needsToken(tt.specs); got != tt.want {
			t.Errorf("needsToken(%v) = %v, want %v", tt.specs, got, tt.want)
		}
	}
}
