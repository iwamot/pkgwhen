// Command pkgwhen lists a package's versions with the date each was
// published, for PyPI, npm, and GitHub Releases.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/iwamot/pkgwhen/internal/github"
	"github.com/iwamot/pkgwhen/internal/npm"
	"github.com/iwamot/pkgwhen/internal/pypi"
	"github.com/iwamot/pkgwhen/internal/release"
	"github.com/iwamot/pkgwhen/internal/spec"
)

var version = devVersion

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
	if s, ok := versionAsked(a.specs); ok {
		return emit(oneOutcome(one(s, token), a.asJSON, now, github.HasToken(token)), stdout, stderr)
	}
	return emit(outcomeOf(a, listAll(a.specs, token), now, github.HasToken(token)), stdout, stderr)
}

// emit writes o, stderr first so a reason reads before the rows it
// explains, and returns its exit code.
func emit(o outcome, stdout, stderr io.Writer) int {
	fmt.Fprint(stderr, said(o.stderr))
	fmt.Fprint(stdout, o.stdout)
	return o.code
}

// one fetches the version named in s. PyPI and npm are read whole, so the
// version is looked up in the list.
func one(s spec.Spec, token string) versionAnswer {
	switch s.Registry {
	case "pypi":
		rs, archived, exists, err := pypi.List(s.Name)
		return versionIn(s, rs, archived, exists, err)
	case "npm":
		rs, exists, err := npm.List(s.Name)
		return versionIn(s, rs, false, exists, err)
	default:
		return oneOnGitHub(s, token)
	}
}

// oneOnGitHub asks for the version by name first. GitHub answers a missing
// version and a missing repository with the same 404, so the list is read on
// that path only.
func oneOnGitHub(s spec.Spec, token string) versionAnswer {
	r, found, err := github.One(s.Name, s.Version, token)
	if err != nil {
		return versionAnswer{spec: s, err: err}
	}
	if found {
		return versionAnswer{spec: s, release: r}
	}
	// The first page answers both questions: whether the repository is
	// visible at all, and which release is the newest. Only the first,
	// because a caller waiting for a release lands here on every try,
	// and reading every page each time would spend the 60 requests an
	// hour allowed without a token within minutes; a release published
	// late from an old draft can sit on a later page and go unnamed.
	rs, exists, err := github.FirstPage(s.Name, token)
	return versionIn(s, rs, false, exists, err)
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
