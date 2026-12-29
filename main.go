// Command pkgwhen lists a package's versions with the date each was
// published, for PyPI, npm, and GitHub Releases.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iwamot/pkgwhen/internal/github"
	"github.com/iwamot/pkgwhen/internal/npm"
	"github.com/iwamot/pkgwhen/internal/period"
	"github.com/iwamot/pkgwhen/internal/pypi"
	"github.com/iwamot/pkgwhen/internal/release"
	"github.com/iwamot/pkgwhen/internal/spec"
)

// Exit codes. A missing version and a missing package are separate because
// a caller waiting in a loop keeps going on the first and has to stop on
// the second: only the version can still turn up.
const (
	exitOK        = 0
	exitNoVersion = 1
	exitUsage     = 2
	exitRegistry  = 3
	exitNoPackage = 4
)

const devVersion = "0.0.0-dev"

var version = devVersion

const defaultLimit = 20

const helpText = `pkgwhen — list a package's versions with the date each was published.

Usage:
  pkgwhen [options] REGISTRY:NAME...
  pkgwhen [--json] REGISTRY:NAME@VERSION

Examples:
  pkgwhen pypi:openai-agents
  pkgwhen pypi:openai-agents npm:typescript --min-age 1d --unmarked -n 1
  pkgwhen npm:@types/node@22.0.0
  pkgwhen github-releases:aubepkg/aube --since 30d

REGISTRY is pypi, npm, or github-releases. NAME is the package name, or
OWNER/REPO for GitHub. Versions are printed newest first by publish date,
at most 20 unless -n or --all is given; the two contradict each other and
are not accepted together. With several packages, one table holds them in
the order given, with a PACKAGE column, and the options apply to each; if
any of them fails, stderr names every one that did and nothing is printed.
With @VERSION, only that version is printed, with the time of day; it takes
one package, and the options that narrow a list are refused rather than
ignored.

Options:
  --min-age DUR   only versions published at least DUR ago (1d, 36h, 2w)
  --since DUR     only versions published within the last DUR
                  (--min-age keeps the older side, --since the newer side)
  --unmarked      omit versions marked yanked, deprecated, or pre
  -n N            print at most N versions of a package (default 20)
  --all           print every version
  --json          print JSON: an object with a versions array and ISO 8601 timestamps,
                  or with several packages, a packages array of such objects
                  see README Compatibility for the field contract
  -h, --help      show this help
  -v, --version   show the version
  --instructions  print the paragraph for the agent's instruction file

Environment:
  GITHUB_TOKEN, then GH_TOKEN, then ` + "`gh auth token`" + `, is used for
  github-releases, and is required for a private repository.

Marks at the end of a row:
  yanked      the version was yanked (PyPI)
  deprecated  the version is deprecated (npm)
  pre         prerelease

Exit codes:
  0  printed
  1  the version given with @VERSION does not exist
  2  usage error: fix the flags or the argument
  3  registry error: check the token or the network, then retry
  4  the package, or the repository on GitHub, does not exist; with several
     packages, this code goes before 3
`

// instructionsText is the paragraph a coding agent needs in order to use
// pkgwhen: when to reach for it, the argument forms, that one call takes
// several packages, what a mark means for
// the agent's own expectations, and what exit 1 means. Which marks exist is
// in --help and in the rows, so only what to do about one is here.
// README.md quotes it verbatim.
const instructionsText = "To find which versions of a package exist and when each was published, use `pkgwhen` instead of curl and an ad-hoc script: `pkgwhen pypi:NAME`, `pkgwhen npm:NAME`, or `pkgwhen github-releases:OWNER/REPO`. To look up several packages, give them all in one call instead of a loop; add `-n 1` for one row each. Add `@VERSION` to print one version on its own; it takes one package and cannot be combined with the options that narrow a list. To narrow a list, use `--min-age 1d` for versions old enough to pass a one-day release age, or `--since 30d` for versions published in the last 30 days. A mark means dependency updaters usually skip that version, so a newer marked version is not a reason to expect a PR; add `--unmarked` to leave marked versions out. Exit 1 means the version does not exist (yet), so rerun while it exits 1 unless stderr says the PyPI project is archived; when waiting for the first release of a new package whose name you have checked, rerun on exit 4 too; on any other exit code, stop and read stderr. On exit 0, stderr says why a table is empty or cut short.\n"

type cliArgs struct {
	showHelp         bool
	showVersion      bool
	showInstructions bool
	window           release.Window
	limit            int
	asJSON           bool
	unmarked         bool
	specs            []spec.Spec
}

// deadOptionsError words the refusal for options that have no effect next to
// @VERSION. Names arrive in --help order, so the list reads the same way in
// the message and in the help.
func deadOptionsError(names []string) error {
	if len(names) == 1 {
		return fmt.Errorf("%s does not apply with @VERSION; drop the flag or the @VERSION", names[0])
	}
	list := strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	return fmt.Errorf("%s do not apply with @VERSION; drop them or the @VERSION", list)
}

func parseArgs(argv []string) (cliArgs, error) {
	a := cliArgs{limit: defaultLimit}
	var limitGiven, allGiven bool
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch arg {
		case "-h", "--help":
			a.showHelp = true
		case "-v", "--version":
			a.showVersion = true
		case "--instructions":
			a.showInstructions = true
		case "--all":
			a.limit = 0
			allGiven = true
		case "--json":
			a.asJSON = true
		case "--unmarked":
			a.unmarked = true
		case "--min-age", "--since", "-n":
			if i+1 >= len(argv) {
				return cliArgs{}, fmt.Errorf("%s needs a value", arg)
			}
			i++
			value := argv[i]
			switch arg {
			case "-n":
				n, err := strconv.Atoi(value)
				if err != nil || n < 1 {
					return cliArgs{}, fmt.Errorf("-n needs a positive integer, got %q", value)
				}
				a.limit = n
				limitGiven = true
			case "--min-age":
				d, err := period.Parse(value)
				if err != nil {
					return cliArgs{}, fmt.Errorf("--min-age: %w", err)
				}
				a.window.MinAge, a.window.MinAgeSet, a.window.MinAgeText = d, true, value
			default:
				d, err := period.Parse(value)
				if err != nil {
					return cliArgs{}, fmt.Errorf("--since: %w", err)
				}
				a.window.Since, a.window.SinceSet, a.window.SinceText = d, true, value
			}
		default:
			if strings.HasPrefix(arg, "-") {
				return cliArgs{}, fmt.Errorf("unknown flag %q; run `pkgwhen --help` for the options", arg)
			}
			s, err := spec.Parse(arg)
			if err != nil {
				return cliArgs{}, err
			}
			a.specs = append(a.specs, s)
		}
	}
	haveSpec := len(a.specs) > 0
	if len(a.specs) > 1 {
		for _, s := range a.specs {
			if s.Version != "" {
				return cliArgs{}, fmt.Errorf("%s: @VERSION takes one package per call; drop the @VERSION or ask for it on its own", s)
			}
		}
	}
	if !haveSpec && !a.showHelp && !a.showVersion && !a.showInstructions {
		return cliArgs{}, fmt.Errorf("no package given; want REGISTRY:NAME[@VERSION]")
	}
	// One version is fetched by name, so the options that narrow a list are
	// read and never used. Silently ignoring them would print a row that has
	// nothing to do with the window the caller asked for, and would freeze
	// that answer into the contract; refusing leaves room to give the pair a
	// meaning later, such as a release-age check on a single version.
	if haveSpec && a.specs[0].Version != "" {
		var dead []string
		if a.window.MinAgeSet {
			dead = append(dead, "--min-age")
		}
		if a.window.SinceSet {
			dead = append(dead, "--since")
		}
		if a.unmarked {
			dead = append(dead, "--unmarked")
		}
		if limitGiven {
			dead = append(dead, "-n")
		}
		if allGiven {
			dead = append(dead, "--all")
		}
		if len(dead) > 0 {
			return cliArgs{}, deadOptionsError(dead)
		}
	}
	// -n and --all ask for two different lengths, and which one wins is
	// decided by the order they were typed. The same pair is already refused
	// next to @VERSION, so refusing it here keeps one answer to the question
	// of what an option that cannot take effect does.
	if haveSpec && limitGiven && allGiven {
		return cliArgs{}, fmt.Errorf("-n and --all contradict each other; drop one")
	}
	// A --min-age longer than --since leaves no room between the edges, so no
	// version can ever match and waiting will not help. Equal edges are left
	// alone: both are inclusive, so they still name a moment. Checked only
	// with a package in hand, so --help keeps working next to stray flags.
	if haveSpec && a.window.MinAgeSet && a.window.SinceSet && a.window.MinAge > a.window.Since {
		return cliArgs{}, fmt.Errorf("--min-age %s is longer than --since %s; nothing can match", a.window.MinAgeText, a.window.SinceText)
	}
	return a, nil
}

// resolveVersion picks the most authoritative version string available.
//
// Priority:
//  1. injected (set via `-ldflags '-X main.version=...'` during a GoReleaser
//     build) when it differs from devVersion.
//  2. info.Main.Version when present and not "(devel)" or "" — this is what
//     `go install module@vX.Y.Z` records, even though ldflags don't apply.
//     Its leading "v" is dropped, so every way of installing prints the
//     version as GoReleaser and the Homebrew cask spell it.
//  3. injected (devVersion) as the final fallback.
func resolveVersion(injected string, info *debug.BuildInfo) string {
	if injected != devVersion {
		return injected
	}
	if info != nil {
		v := info.Main.Version
		if v != "" && v != "(devel)" {
			return strings.TrimPrefix(v, "v")
		}
	}
	return injected
}

// infoText is what the options that ask about pkgwhen itself print, or ""
// when none was given. One is answered per call: the help before the
// version, and the version before the instructions.
func infoText(a cliArgs, version string) string {
	switch {
	case a.showHelp:
		return helpText
	case a.showVersion:
		return version + "\n"
	case a.showInstructions:
		return instructionsText
	}
	return ""
}

// lookup says which half of REGISTRY:NAME@VERSION the registry does not have.
// The two need different next steps: a name to check, or a version to wait
// for.
type lookup int

const (
	lookupFound lookup = iota
	lookupNoVersion
	lookupNoPackage
)

// missing turns "does the package exist" into the lookup for a version that
// was not found.
func missing(packageExists bool) lookup {
	if packageExists {
		return lookupNoVersion
	}
	return lookupNoPackage
}

// fromList answers for the version named in s from the list of its package.
// On PyPI versions are equal as PEP 440 has it, so that 2.32 finds 2.32.0. On
// GitHub a tag with or without the leading "v" is found too, as by its own
// lookup, but after one spelled the same. On npm only a version spelled the
// same is found. One that GitHub's own lookup did not find is looked for here
// as well: a version just published can already be listed while that lookup
// still answers 404, and calling it missing would name that same version as
// the newest one that exists.
func fromList(s spec.Spec, rs []release.Release, packageExists bool) (release.Release, lookup, []release.Release) {
	find := release.Find
	if s.Registry == "pypi" {
		find = pypi.Find
	}
	r, ok := find(rs, s.Version)
	if !ok && s.Registry == "github-releases" {
		r, ok = find(rs, github.AlternateTag(s.Version))
	}
	if ok {
		return r, lookupFound, nil
	}
	return release.Release{}, missing(packageExists), rs
}

// list fetches every version the registry knows for s. found is false when
// the package itself does not exist. GitHub is read to the last page even
// when fewer releases will be shown: it orders releases by creation, not
// publication, so a later page can hold the newest one, and the count of
// the rest is only right when all of them are in hand.
func list(s spec.Spec, token string) ([]release.Release, bool, error) {
	switch s.Registry {
	case "pypi":
		rs, _, found, err := pypi.List(s.Name)
		return rs, found, err
	case "npm":
		return npm.List(s.Name)
	default:
		return github.List(s.Name, token)
	}
}

// versionAnswer is what the registry said about the version named in spec:
// the release, which half of the argument is missing, or why there is no
// answer. others are the versions that do exist when that one does not,
// because the message names the latest of them and nothing else prints it.
// archived is true for a PyPI project that is archived, which can never get a
// missing version until it is unarchived.
type versionAnswer struct {
	spec     spec.Spec
	release  release.Release
	kind     lookup
	others   []release.Release
	archived bool
	err      error
}

// one fetches the version named in s. PyPI and npm are read whole, so the
// version is looked up in the list. GitHub answers a missing version and a
// missing repository with the same 404, so it reads the list on that path
// only.
func one(s spec.Spec, token string) versionAnswer {
	v := versionAnswer{spec: s}
	var rs []release.Release
	var exists bool
	switch s.Registry {
	case "pypi":
		rs, v.archived, exists, v.err = pypi.List(s.Name)
	case "npm":
		rs, exists, v.err = npm.List(s.Name)
	default:
		var found bool
		v.release, found, v.err = github.One(s.Name, s.Version, token)
		if v.err != nil || found {
			return v
		}
		// The first page answers both questions: whether the repository is
		// visible at all, and which release is the newest. Only the first,
		// because a caller waiting for a release lands here on every try,
		// and reading every page each time would spend the 60 requests an
		// hour allowed without a token within minutes; a release published
		// late from an old draft can sit on a later page and go unnamed.
		rs, exists, v.err = github.FirstPage(s.Name, token)
	}
	if v.err == nil {
		v.release, v.kind, v.others = fromList(s, rs, exists)
	}
	return v
}

// notFound words the exit-1 and exit-4 lines. A missing version names the
// newest one that does exist, because nothing else is printed to read it
// from; a missing name sends the caller to check it, or on GitHub to the
// token, because a private repository answers 404 there just like a missing
// one.
func notFound(s spec.Spec, kind lookup, others []release.Release, now time.Time, haveToken, archived bool) string {
	if kind == lookupNoVersion {
		msg := fmt.Sprintf("%s: version not found", s)
		if latest, ok := release.Latest(others); ok {
			msg += "; latest is " + release.Describe(latest, now)
		}
		if archived {
			return msg + "; project is archived and cannot publish new versions until unarchived"
		}
		return msg + fmt.Sprintf("; run `pkgwhen %s:%s` to see the versions that exist", s.Registry, s.Name)
	}
	switch s.Registry {
	case "github-releases":
		if haveToken {
			return fmt.Sprintf("%s: repository not found on github (or private, and the token cannot see it)", s)
		}
		return fmt.Sprintf("%s: repository not found on github (or private; set GITHUB_TOKEN or run `gh auth login`)", s)
	default:
		return fmt.Sprintf("%s: package not found on %s (or not visible yet); check the name", s, s.Registry)
	}
}

// notes lists why a successful call's table is empty, in words. They go to
// stderr, ahead of the table, so the reason reads before the rows it
// explains and stdout carries the table alone. all is the list as the
// registry gave it, before the window narrowed it: with nothing in it the
// window note would blame the window for a list that was empty to begin
// with, so the two are exclusive.
func notes(registry string, all []release.Release, now time.Time, w release.Window) []string {
	if len(all) == 0 {
		return []string{release.NoVersions(registry)}
	}
	if note := release.Note(all, now, w); note != "" {
		return []string{note}
	}
	return nil
}

// outcome is what a call leaves behind once the registry has answered: the
// document for stdout, the lines for stderr, and the exit code. Building it
// apart from the fetch keeps the output contract checkable without a
// registry on the other end.
type outcome struct {
	stdout string
	stderr []string
	code   int
}

// answer is what the registry said about one package: its versions, whether
// it exists at all, or why there is no answer.
type answer struct {
	spec     spec.Spec
	releases []release.Release
	found    bool
	err      error
}

// failure words why r has nothing to list, with the exit code for it, or is
// "" when it has an answer.
func failure(r answer, now time.Time, haveToken bool) (string, int) {
	switch {
	case r.err != nil:
		return fmt.Sprintf("%s: %v", r.spec, r.err), exitRegistry
	case !r.found:
		return notFound(r.spec, lookupNoPackage, nil, now, haveToken, false), exitNoPackage
	}
	return "", exitOK
}

// oneOutcome answers @VERSION. A version not found prints nothing to
// stdout, so a caller reading it never mistakes the message for the line.
func oneOutcome(v versionAnswer, asJSON bool, now time.Time, haveToken bool) outcome {
	r := answer{spec: v.spec, found: v.kind != lookupNoPackage, err: v.err}
	if line, code := failure(r, now, haveToken); code != exitOK {
		return outcome{stderr: []string{line}, code: code}
	}
	if v.kind == lookupNoVersion {
		return outcome{stderr: []string{notFound(v.spec, v.kind, v.others, now, haveToken, v.archived)}, code: exitNoVersion}
	}
	if asJSON {
		return outcome{stdout: release.JSON(v.spec.Registry, v.spec.Name, []release.Release{v.release}, 0, now)}
	}
	return outcome{stdout: release.Line(v.release, now)}
}

// listing is what is shown of an answer, with the lines that say why it is
// empty.
func listing(a cliArgs, r answer, now time.Time) (release.Listing, []string) {
	kept := release.Filter(r.releases, now, a.window)
	reasons := notes(r.spec.Registry, r.releases, now, a.window)
	if a.unmarked {
		if note := release.UnmarkedNote(kept, now); note != "" {
			reasons = append(reasons, note)
		}
		kept = release.Unmarked(kept)
	}
	release.Sort(kept)
	kept, more := release.Limit(kept, a.limit)
	return release.Listing{Registry: r.spec.Registry, Name: r.spec.Name, Releases: kept, More: more}, reasons
}

// listOutcome answers a list of one package. The count of versions cut is a
// field in the JSON document, so only the table needs it said in words.
func listOutcome(a cliArgs, r answer, now time.Time, haveToken bool) outcome {
	if line, code := failure(r, now, haveToken); code != exitOK {
		return outcome{stderr: []string{line}, code: code}
	}
	l, reasons := listing(a, r, now)
	if a.asJSON {
		return outcome{stdout: release.JSON(l.Registry, l.Name, l.Releases, l.More, now), stderr: reasons}
	}
	if l.More > 0 {
		reasons = append(reasons, release.More(l.More))
	}
	return outcome{stdout: release.Table(l.Releases, now), stderr: reasons}
}

// listsOutcome answers a list of several packages. One that failed leaves
// stdout empty, as any other failure does, so every one that failed is named
// at once. A package that does not exist decides the exit code: the call
// cannot succeed until its name is changed, whatever a retry does for the
// rest.
func listsOutcome(a cliArgs, rs []answer, now time.Time, haveToken bool) outcome {
	var failed outcome
	var o outcome
	var ls []release.Listing
	cut := 0
	for _, r := range rs {
		if line, code := failure(r, now, haveToken); code != exitOK {
			failed.stderr = append(failed.stderr, line)
			failed.code = max(failed.code, code)
			continue
		}
		l, reasons := listing(a, r, now)
		for _, reason := range reasons {
			o.stderr = append(o.stderr, fmt.Sprintf("%s: %s", r.spec, reason))
		}
		if l.More > 0 {
			cut++
		}
		ls = append(ls, l)
	}
	if failed.code != exitOK {
		return failed
	}
	if a.asJSON {
		o.stdout = release.JSONs(ls, now)
		return o
	}
	if cut > 0 {
		o.stderr = append(o.stderr, release.MoreOfSeveral(cut))
	}
	o.stdout = release.Tables(ls, now)
	return o
}

// outcomeOf answers a list of the packages in rs. One package on its own has
// no PACKAGE column and no packages array around it.
func outcomeOf(a cliArgs, rs []answer, now time.Time, haveToken bool) outcome {
	if len(rs) == 1 {
		return listOutcome(a, rs[0], now, haveToken)
	}
	return listsOutcome(a, rs, now, haveToken)
}

// emit writes o, stderr first so a reason reads before the rows it
// explains, and returns its exit code.
func emit(o outcome, stdout, stderr io.Writer) int {
	for _, line := range o.stderr {
		fmt.Fprintf(stderr, "pkgwhen: %s\n", line)
	}
	fmt.Fprint(stdout, o.stdout)
	return o.code
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv []string, stdout, stderr io.Writer) int {
	a, err := parseArgs(argv)
	if err != nil {
		fmt.Fprintln(stderr, "pkgwhen:", err)
		return exitUsage
	}
	info, _ := debug.ReadBuildInfo()
	if text := infoText(a, resolveVersion(version, info)); text != "" {
		fmt.Fprint(stdout, text)
		return exitOK
	}

	now := time.Now().UTC()
	// Read once: Token() may shell out to gh, and the wording of a GitHub
	// 404 depends on whether one was in hand.
	var token string
	if needsToken(a.specs) {
		token = github.Token()
	}
	if s := a.specs[0]; s.Version != "" {
		return emit(oneOutcome(one(s, token), a.asJSON, now, token != ""), stdout, stderr)
	}
	return emit(outcomeOf(a, listAll(a.specs, token), now, token != ""), stdout, stderr)
}

// needsToken reports whether any of specs is on GitHub, the one registry
// that is asked with a token.
func needsToken(specs []spec.Spec) bool {
	return slices.ContainsFunc(specs, func(s spec.Spec) bool { return s.Registry == "github-releases" })
}

// listAll asks the registries about every package at the same time, and
// answers in the order given.
func listAll(specs []spec.Spec, token string) []answer {
	answers := make([]answer, len(specs))
	var wg sync.WaitGroup
	for i, s := range specs {
		wg.Go(func() {
			rs, found, err := list(s, token)
			answers[i] = answer{spec: s, releases: rs, found: found, err: err}
		})
	}
	wg.Wait()
	return answers
}
