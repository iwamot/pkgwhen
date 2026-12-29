# pkgwhen

[![release](https://img.shields.io/github/v/release/iwamot/pkgwhen)](https://github.com/iwamot/pkgwhen/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/iwamot/pkgwhen)](https://pkg.go.dev/github.com/iwamot/pkgwhen)

List a package's versions with the date each was published. Built for coding agents that keep dependencies current from the shell.

```
$ pkgwhen pypi:openai-agents
VERSION  PUBLISHED   AGE
0.22.0   2026-08-19  18d
0.21.1   2026-08-16  20d
0.21.0   2026-08-15  22d
...
0.0.1    2025-03-04  550d  yanked
```

One argument names the registry and the package. PyPI, npm, and GitHub Releases come back in the same table, newest first, with the age of each version and a mark on the ones dependency updaters usually skip.

## Why

An agent that keeps dependencies current keeps asking the same question: when did this version come out? A release-age rule (Renovate's `minimumReleaseAge`, uv's `exclude-newer`, pnpm's `minimumReleaseAge`) holds a version back until it is a day old, so "why is there no PR yet" and "is this pin the latest" both come down to a publish date.

The registries answer it, but not in one shape. npm has `npm view PKG time --json`, which returns every version in one dictionary. PyPI has a JSON API and no command. GitHub has `gh release list`. So the agent fetches the JSON with curl and writes five to ten lines of Python to pull out the dates. In one month of the author's Claude Code sessions, that happened 132 times.

`pkgwhen` is those lines, made into a command. For GitHub it is not a replacement for `gh release list`; it is the same answer in the same table as the other two.

## Setup

Install it where the agent runs:

```bash
brew install iwamot/tap/pkgwhen
```

Or with Go:

```bash
go install github.com/iwamot/pkgwhen@latest
```

Or download a prebuilt binary from the [Releases page](https://github.com/iwamot/pkgwhen/releases).

Then tell the agent to use it, in `CLAUDE.md`, `AGENTS.md`, or whichever file your agent reads:

```markdown
To find which versions of a package exist and when each was published, use `pkgwhen` instead of curl and an ad-hoc script: `pkgwhen pypi:NAME`, `pkgwhen npm:NAME`, or `pkgwhen github-releases:OWNER/REPO`. To look up several packages, give them all in one call instead of a loop; add `-n 1` for one row each. Add `@VERSION` to print one version on its own; it takes one package and cannot be combined with the options that narrow a list. To narrow a list, use `--min-age 1d` for versions old enough to pass a one-day release age, or `--since 30d` for versions published in the last 30 days. A mark means dependency updaters usually skip that version, so a newer marked version is not a reason to expect a PR; add `--unmarked` to leave marked versions out. Exit 1 means the version does not exist (yet), so rerun while it exits 1 unless stderr says the PyPI project is archived; when waiting for the first release of a new package whose name you have checked, rerun on exit 4 too; on any other exit code, stop and read stderr. On exit 0, stderr says why a table is empty or cut short.
```

That paragraph is all the agent needs. `pkgwhen --instructions` prints the same paragraph, for setup scripts and machines where this page is not at hand.

## What the agent sees

Checking whether a version has passed a one-day release age. Only versions published at least a day ago are listed, so the newest one being absent is the answer:

```
$ pkgwhen --min-age 1d -n 3 npm:@types/node
pkgwhen: 2356 more versions; pass -n N or --all to see them
VERSION  PUBLISHED   AGE
26.4.1   2026-09-01  4d
26.4.0   2026-08-27  10d
26.3.0   2026-08-24  12d
```

Only the table goes to stdout. Anything the answer needs a sentence for — a cut list, a window that dropped everything — is a `pkgwhen:` line on stderr, so `awk` over stdout reads rows and nothing else.

Use `--unmarked` when prereleases or other marked versions push the newest unmarked version beyond the first 20 rows. It removes `pre`, `yanked`, and `deprecated` versions before applying `-n`; it can be combined with either date option. This is a filter on pkgwhen's marks, not a prediction of what Renovate or another updater will choose. If every version in the requested date window is marked, the table is empty and stderr names the newest marked one.

Several packages in one call, here the newest version of each that has passed a one-day release age:

```
$ pkgwhen --min-age 1d --unmarked -n 1 pypi:slack-bolt npm:typescript github-releases:astral-sh/uv
pkgwhen: 3 packages have more versions; pass -n N or --all to see them
PACKAGE                       VERSION  PUBLISHED   AGE
pypi:slack-bolt               1.31.2   2026-12-16  13d
npm:typescript                7.1.2    2026-12-17  11d
github-releases:astral-sh/uv  0.14.0   2026-12-17  11d
```

The registries are asked at the same time. If any package fails, stderr names every one that did and stdout stays empty, so a list with a gap never reads as a full one.

A window that leaves nothing says why on stderr, and names the nearest version it dropped, so an empty table is never silent:

```
$ pkgwhen --since 1d pypi:openai-agents
pkgwhen: no version published in the last 1d; latest is 0.22.0, published 19d ago
VERSION  PUBLISHED  AGE
```

One version, with the time of day. The tag on GitHub is `v2.2.12`, and the plain version finds it too:

```
$ pkgwhen github-releases:aubepkg/aube@2.2.12
v2.2.12  2026-09-06T00:44:39Z  13h
```

A version that is not there yet. Nothing is printed on stdout and the exit code is 1, so a loop can wait for a version that was just published; a name the registry has never heard of exits 4 instead, so the same loop stops on a typo. Before waiting on `github-releases`, pass a token: without one the API allows 60 requests an hour, which this loop spends in about ten minutes, and a private repository answers 404 exactly like a missing one. The `|| [ $? -ne 1 ]` ends the loop on any other exit code, so a rate limit or an unreachable registry stops it instead of retrying forever:

```
$ pkgwhen npm:welt-io-x@1.2.3
pkgwhen: npm:welt-io-x@1.2.3: version not found; latest is 1.2.2, published 3d ago; run `pkgwhen npm:welt-io-x` to see the versions that exist
$ until pkgwhen npm:welt-io-x@1.2.3 || [ $? -ne 1 ]; do sleep 30; done
```

For a missing version of an existing PyPI project, stderr also reports when PyPI confirms the project is archived. Stop waiting if you see that message. PyPI blocks new uploads while the project is archived, and the command still exits 1.

The first release of a brand-new package is the one wait that needs both codes, because until it lands the package itself is not there either:

```
$ until pkgwhen npm:welt-io-x@1.0.0; do rc=$?; [ $rc -eq 1 ] || [ $rc -eq 4 ] || break; sleep 30; done
```

Registry requests time out after 60 seconds each. A script that needs an upper bound on the whole wait loop can use `timeout`.

A repository that tags without publishing releases. The table is empty and the exit code is 0, because the name was found and the answer is simply that there is nothing to list:

```
$ pkgwhen github-releases:iwamot/blog
pkgwhen: no releases published (the repository may have tags but no releases)
VERSION  PUBLISHED  AGE
```

The same list as JSON, for a script that compares rather than reads:

```
$ pkgwhen --json -n 1 pypi:openai-agents
{
  "registry": "pypi",
  "name": "openai-agents",
  "versions": [
    {
      "version": "0.22.0",
      "published": "2026-08-19T13:45:19Z",
      "age_seconds": 1557272,
      "yanked": false,
      "deprecated": false,
      "prerelease": false
    }
  ],
  "more": 118
}
```

## Reference

```
$ pkgwhen --help
pkgwhen — list a package's versions with the date each was published.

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
  GITHUB_TOKEN, then GH_TOKEN, then `gh auth token`, is used for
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
```

- Versions are ordered by publish date, not by version number, so a patch to an older line appears where it was published. To compare two versions, ask for each with `@VERSION`.
- Ages are measured from the current UTC time. The table shows whole days, hours below a day, minutes below an hour, and seconds below a minute; `--min-age` and `--since` compare the full publish time the registry gives, which can be finer than the second that is printed.
- npm: the full packument is fetched, because only it carries publish dates. For a large package that is a few megabytes, compressed in transit.
- PyPI: versions come from the file names on the Simple Index, read the way uv reads them. Wheels and source distributions count; eggs, Windows installers, and versions that are not PEP 440 are left out, and two spellings of one version, such as `69.3` and `69.3.0`, are one version. `@VERSION` matches the same way, so `@2.32` finds `2.32.0`. A version's date is the earliest upload among its files. uv's `exclude-newer` goes by the upload time of each file, so it can see the version a little later, once a file it can use is up. A version is marked `yanked` when any of its files is, which is how Renovate reads it.
- GitHub: the date is `published_at`, which is what Renovate uses and which can trail the draft's creation by as long as the draft took to finish. Draft releases are dropped. `GITHUB_TOKEN`, `GH_TOKEN`, or `gh auth token` is used when available; without one, the API allows 60 requests an hour. Either that limit or the short-term one is reported as a rate limit with how long to wait, rather than as a bare 403. A list reads every page, 100 releases each, because GitHub orders releases by creation and a later page can hold the newest publication. When `@VERSION` is not found, only the first page is read to name the latest release, so a release published late from an old draft can go unnamed there.
- An empty answer says which kind it is, on stderr, and still exits 0. A window that dropped everything names the nearest version it dropped; a package the registry has but with nothing to list — a GitHub repository that tags without releasing, say — says that instead. A version the registry does not have exits 1 and names the latest one that does exist; a package or repository it does not have exits 4, because the next step differs: wait, or check the name.
- A registry answer that is neither the document nor a 404 exits 3 and carries the next step: a rate limit says how long to wait, a 5xx says the registry is failing and to retry later, a 200 with something else in it, such as a proxy's page, says to check the network, a GitHub 401 or 403 says to look at the token when one was sent, and any other status says the registry is refusing this request, where a second try is the most that helps.
- Nothing is cached and nothing is written. Every call asks the registry.

## Compatibility

From 1.0, a script can rely on the following within a major version. The wording on stderr is not part of it: read the exit code and the JSON.

| What | Promise |
|---|---|
| Exit codes | 0 to 4 keep their meanings, and a situation that exits with one code keeps exiting with it. With several packages, any failure fails the call, and 4 goes before 3. |
| stdout | The table, the one line, or the JSON document on exit 0, and nothing on any other exit code. No sentences. |
| stderr | `pkgwhen:` lines: on exit 0, why a table is empty or cut short; otherwise, why the call failed and what to do next. The wording can change. |
| JSON | `registry`, `name`, `versions`, and `more`, and in each version `version`, `published`, `age_seconds`, `yanked`, `deprecated`, and `prerelease`, keep their names, types, and meanings. `versions` is an array even when empty. Fields can be added, so skip the ones you do not know. |
| JSON of several packages | `packages` is an array of such objects, in the order given. It is there only when the call names more than one package. |
| Times | `published` is RFC 3339 in UTC, to the whole second. `age_seconds` is a whole number of seconds, never negative. |
| Order | Packages as given. Within one, newest publish time first; versions published at the same instant by version string, descending. Never by version number. |
| `more` | How many versions the count cut, after date and `--unmarked` filters; 0 when nothing was cut. |
| Date options | `--min-age` keeps versions published at least DUR ago, and `--since` those published within the last DUR. Both edges are inclusive. |
| `--unmarked` | Removes versions marked `pre`, `yanked`, or `deprecated` before applying the count limit. It can be combined with date options. |
| Table | A header line, then one row per version: version, publish date, age, and marks. The width of the spacing is not fixed. |
| One line | Version, publish time in RFC 3339, age, and marks, separated by spaces. |
| Arguments | A combination refused today stays refused: date options, `--unmarked`, `-n`, or `--all` next to `@VERSION`; `-n` with `--all`; and date options that cannot both match. |
| Side effects | None: nothing is cached or written. A GitHub token is taken from `GITHUB_TOKEN`, then `GH_TOKEN`, then `gh auth token`. |
| Platforms | Prebuilt for Linux, macOS, and Windows on amd64 and arm64. `go install` works on the oldest Go release still supported upstream. |

## License

MIT
