package main

import (
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/iwamot/pkgwhen/internal/github"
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

const defaultLimit = 20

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
// the message and in the help. Without any there is nothing to refuse.
func deadOptionsError(names []string) error {
	switch len(names) {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("%s does not apply with @VERSION; drop the flag or the @VERSION", names[0])
	}
	list := strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	return fmt.Errorf("%s do not apply with @VERSION; drop them or the @VERSION", list)
}

// typed is what a command line says, and whether it says how many versions to
// print: the limit alone does not tell the default from the same number given,
// nor --all from a zero.
type typed struct {
	cliArgs
	limitGiven bool
	allGiven   bool
}

// parseArgs reads a command line that can be answered.
func parseArgs(argv []string) (cliArgs, error) {
	t, err := readArgs(argv)
	if err != nil {
		return cliArgs{}, err
	}
	if err := contradiction(t); err != nil {
		return cliArgs{}, err
	}
	return t.cliArgs, nil
}

// readArgs reads every argument on its own. The first one that cannot be read
// is the one refused.
func readArgs(argv []string) (typed, error) {
	t := typed{cliArgs: cliArgs{limit: defaultLimit}}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch arg {
		case "-h", "--help":
			t.showHelp = true
		case "-v", "--version":
			t.showVersion = true
		case "--instructions":
			t.showInstructions = true
		case "--all":
			t.limit = 0
			t.allGiven = true
		case "--json":
			t.asJSON = true
		case "--unmarked":
			t.unmarked = true
		case "--min-age", "--since", "-n":
			if i+1 >= len(argv) {
				return typed{}, fmt.Errorf("%s needs a value", arg)
			}
			i++
			with, err := withValue(t, arg, argv[i])
			if err != nil {
				return typed{}, err
			}
			t = with
		default:
			if strings.HasPrefix(arg, "-") {
				return typed{}, fmt.Errorf("unknown flag %q; run `pkgwhen --help` for the options", arg)
			}
			s, err := spec.Parse(arg)
			if err != nil {
				return typed{}, err
			}
			t.specs = append(t.specs, s)
		}
	}
	return t, nil
}

// withValue is before with what option, which is -n, --min-age, or --since,
// sets to value.
func withValue(before typed, option, value string) (typed, error) {
	t := before
	if option == "-n" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			return typed{}, fmt.Errorf("-n needs a positive integer, got %q", value)
		}
		t.limit, t.limitGiven = n, true
		return t, nil
	}
	d, err := period.Parse(value)
	if err != nil {
		return typed{}, fmt.Errorf("%s: %w", option, err)
	}
	if option == "--min-age" {
		t.window.MinAge, t.window.MinAgeSet, t.window.MinAgeText = d, true, value
	} else {
		t.window.Since, t.window.SinceSet, t.window.SinceText = d, true, value
	}
	return t, nil
}

// contradiction words why what t says cannot be answered as a whole, or is
// nil when it can.
func contradiction(t typed) error {
	if len(t.specs) == 0 {
		// Without a package there is nothing for the other options to
		// contradict, so --help keeps working next to stray flags.
		if t.showHelp || t.showVersion || t.showInstructions {
			return nil
		}
		return errors.New("no package given; want REGISTRY:NAME[@VERSION]")
	}
	if s, ok := versionAsked(t.specs); ok {
		if len(t.specs) > 1 {
			return fmt.Errorf("%s: @VERSION takes one package per call; drop the @VERSION or ask for it on its own", s)
		}
		return deadOptionsError(deadOptions(t))
	}
	// -n and --all ask for two different lengths, and which one wins is
	// decided by the order they were typed. The same pair is already refused
	// next to @VERSION, so refusing it here keeps one answer to the question
	// of what an option that cannot take effect does.
	if t.limitGiven && t.allGiven {
		return errors.New("-n and --all contradict each other; drop one")
	}
	// A --min-age longer than --since leaves no room between the edges, so no
	// version can ever match and waiting will not help. Equal edges are left
	// alone: both are inclusive, so they still name a moment.
	if t.window.MinAgeSet && t.window.SinceSet && t.window.MinAge > t.window.Since {
		return fmt.Errorf("--min-age %s is longer than --since %s; nothing can match", t.window.MinAgeText, t.window.SinceText)
	}
	return nil
}

// deadOptions are the options in t that narrow a list, in --help order. One
// version is fetched by name, so next to @VERSION they are read and never
// used. Silently ignoring them would print a row that has nothing to do with
// the window the caller asked for, and would freeze that answer into the
// contract; refusing leaves room to give the pair a meaning later, such as a
// release-age check on a single version.
func deadOptions(t typed) []string {
	var dead []string
	if t.window.MinAgeSet {
		dead = append(dead, "--min-age")
	}
	if t.window.SinceSet {
		dead = append(dead, "--since")
	}
	if t.unmarked {
		dead = append(dead, "--unmarked")
	}
	if t.limitGiven {
		dead = append(dead, "-n")
	}
	if t.allGiven {
		dead = append(dead, "--all")
	}
	return dead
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

// versionIn is the answer for the version named in s from what the registry
// said about its package: the list of it, whether the project is archived,
// whether the package exists, or why there is no answer.
func versionIn(s spec.Spec, rs []release.Release, archived, packageExists bool, err error) versionAnswer {
	if err != nil {
		return versionAnswer{spec: s, err: err}
	}
	r, kind, others := fromList(s, rs, packageExists)
	return versionAnswer{spec: s, release: r, kind: kind, others: others, archived: archived}
}

// versionNotFound words the exit-1 line. It names the newest version that does
// exist, because nothing else is printed to read it from.
func versionNotFound(s spec.Spec, others []release.Release, archived bool, now time.Time) string {
	msg := fmt.Sprintf("%s: version not found", s)
	if latest, ok := release.Latest(others); ok {
		msg += "; latest is " + release.Describe(latest, now)
	}
	if archived {
		return msg + "; project is archived and cannot publish new versions until unarchived"
	}
	return msg + fmt.Sprintf("; run `pkgwhen %s:%s` to see the versions that exist", s.Registry, s.Name)
}

// packageNotFound words the exit-4 line. It sends the caller to check the
// name, or on GitHub to the token, because a private repository answers 404
// there just like a missing one.
func packageNotFound(s spec.Spec, haveToken bool) string {
	switch {
	case s.Registry != "github-releases":
		return fmt.Sprintf("%s: package not found on %s (or not visible yet); check the name", s, s.Registry)
	case haveToken:
		return fmt.Sprintf("%s: repository not found on github (or private, and the token cannot see it)", s)
	}
	return fmt.Sprintf("%s: repository not found on github (or private; set GITHUB_TOKEN or run `gh auth login`)", s)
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
func failure(r answer, haveToken bool) (string, int) {
	switch {
	case r.err != nil:
		return fmt.Sprintf("%s: %v", r.spec, r.err), exitRegistry
	case !r.found:
		return packageNotFound(r.spec, haveToken), exitNoPackage
	}
	return "", exitOK
}

// failures are the lines of every one of rs that failed, with the exit code
// for them all. A package that does not exist decides it: the call cannot
// succeed until its name is changed, whatever a retry does for the rest.
func failures(rs []answer, haveToken bool) (lines []string, code int) {
	for _, r := range rs {
		if line, c := failure(r, haveToken); c != exitOK {
			lines = append(lines, line)
			code = max(code, c)
		}
	}
	return lines, code
}

// oneOutcome answers @VERSION. A version not found prints nothing to
// stdout, so a caller reading it never mistakes the message for the line.
func oneOutcome(v versionAnswer, asJSON bool, now time.Time, haveToken bool) outcome {
	r := answer{spec: v.spec, found: v.kind != lookupNoPackage, err: v.err}
	if line, code := failure(r, haveToken); code != exitOK {
		return outcome{stderr: []string{line}, code: code}
	}
	if v.kind == lookupNoVersion {
		return outcome{stderr: []string{versionNotFound(v.spec, v.others, v.archived, now)}, code: exitNoVersion}
	}
	if asJSON {
		return outcome{stdout: release.JSON(v.spec.Registry, v.spec.Name, []release.Release{v.release}, 0, now)}
	}
	return outcome{stdout: release.Line(v.release, now)}
}

// listing is what is shown of an answer.
func listing(a cliArgs, r answer, now time.Time) release.Listing {
	kept := release.Filter(r.releases, now, a.window)
	if a.unmarked {
		kept = release.Unmarked(kept)
	}
	kept, more := release.Limit(release.Sorted(kept), a.limit)
	return release.Listing{Registry: r.spec.Registry, Name: r.spec.Name, Releases: kept, More: more}
}

// reasons lists why nothing is shown of an answer, in words, or is empty when
// something is.
func reasons(a cliArgs, r answer, now time.Time) []string {
	if why := notes(r.spec.Registry, r.releases, now, a.window); len(why) > 0 || !a.unmarked {
		return why
	}
	if note := release.UnmarkedNote(release.Filter(r.releases, now, a.window), now); note != "" {
		return []string{note}
	}
	return nil
}

// listOutcome answers a list of one package. The count of versions cut is a
// field in the JSON document, so only the table needs it said in words.
func listOutcome(a cliArgs, r answer, now time.Time, haveToken bool) outcome {
	if line, code := failure(r, haveToken); code != exitOK {
		return outcome{stderr: []string{line}, code: code}
	}
	l, why := listing(a, r, now), reasons(a, r, now)
	if a.asJSON {
		return outcome{stdout: release.JSON(l.Registry, l.Name, l.Releases, l.More, now), stderr: why}
	}
	if l.More > 0 {
		why = append(why, release.More(l.More))
	}
	return outcome{stdout: release.Table(l.Releases, now), stderr: why}
}

// listsOutcome answers a list of several packages. One that failed leaves
// stdout empty, as any other failure does, so every one that failed is named
// at once.
func listsOutcome(a cliArgs, rs []answer, now time.Time, haveToken bool) outcome {
	if lines, code := failures(rs, haveToken); code != exitOK {
		return outcome{stderr: lines, code: code}
	}
	ls, why := listings(a, rs, now), reasonsOfEach(a, rs, now)
	if a.asJSON {
		return outcome{stdout: release.JSONs(ls, now), stderr: why}
	}
	if n := cutShort(ls); n > 0 {
		why = append(why, release.MoreOfSeveral(n))
	}
	return outcome{stdout: release.Tables(ls, now), stderr: why}
}

// listings are what is shown of each of rs.
func listings(a cliArgs, rs []answer, now time.Time) []release.Listing {
	var ls []release.Listing
	for _, r := range rs {
		ls = append(ls, listing(a, r, now))
	}
	return ls
}

// reasonsOfEach are the reasons of each of rs, behind the package they are
// about.
func reasonsOfEach(a cliArgs, rs []answer, now time.Time) []string {
	var lines []string
	for _, r := range rs {
		for _, why := range reasons(a, r, now) {
			lines = append(lines, fmt.Sprintf("%s: %s", r.spec, why))
		}
	}
	return lines
}

// cutShort is how many of ls the limit cut versions of.
func cutShort(ls []release.Listing) int {
	n := 0
	for _, l := range ls {
		if l.More > 0 {
			n++
		}
	}
	return n
}

// outcomeOf answers a list of the packages in rs. One package on its own has
// no PACKAGE column and no packages array around it.
func outcomeOf(a cliArgs, rs []answer, now time.Time, haveToken bool) outcome {
	if len(rs) == 1 {
		return listOutcome(a, rs[0], now, haveToken)
	}
	return listsOutcome(a, rs, now, haveToken)
}

// said is what is written to stderr for lines: each one behind the name of
// the program.
func said(lines []string) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString("pkgwhen: " + line + "\n")
	}
	return b.String()
}

// versionAsked is the package asked about for one of its versions, and ok is
// false when it is lists that are asked for.
func versionAsked(specs []spec.Spec) (s spec.Spec, ok bool) {
	if i := slices.IndexFunc(specs, func(s spec.Spec) bool { return s.Version != "" }); i >= 0 {
		return specs[i], true
	}
	return spec.Spec{}, false
}

// needsToken reports whether any of specs is on GitHub, the one registry
// that is asked with a token.
func needsToken(specs []spec.Spec) bool {
	return slices.ContainsFunc(specs, func(s spec.Spec) bool { return s.Registry == "github-releases" })
}
