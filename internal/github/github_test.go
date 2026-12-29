package github

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

var tags = []string{
	"v2.2.12", "2.2.12", "v2.2.12#x", "v2.2.12%20", "release/1.0", "v1?per_page=1", "a b", "v", "vv1", "日本語", "@scope/pkg@1.0.0", "..",
}

// repos are names GitHub can have, and ones it cannot: those are asked for
// whole too, so that they are not taken for another endpoint.
var repos = []string{
	"aubepkg/aube", "a/b.c-d_e", "cli/cli#x", "cli/cli?x=1", "cli/cli%20", "cli/cli%zz", "cli/a b", "c#li/cli", "c?li/cli", "cli/日本語",
}

// repoPath is an address of two path segments under /repos, in the characters
// RFC 3986 lets a segment hold: any other is written as a percent escape.
var repoPath = regexp.MustCompile(`^https://api\.github\.com/repos/((?:[A-Za-z0-9._~!$&'()*+,;=:@-]|%[0-9A-F]{2})+)/((?:[A-Za-z0-9._~!$&'()*+,;=:@-]|%[0-9A-F]{2})+)$`)

// The address holds the owner and the repository as one segment each, and
// both read back as given. Names GitHub can have need no escape: an owner is
// letters, digits, and hyphens, up to 39 of them, and a repository can have
// dots and underscores as well, up to 100.
func TestRepoURLHoldsTheOwnerAndTheRepositoryAsASegmentEach(t *testing.T) {
	valid := map[string]bool{}
	var owners, names []string
	for _, owner := range []string{"a", "0", "iwamot", "Astral-SH", "a-b-c", strings.Repeat("o", 39)} {
		valid[owner] = true
		owners = append(owners, owner)
	}
	for _, name := range []string{"r", "7", "uv", ".github", "b.c-d_e", "-", "_", "...", "R.js", strings.Repeat("r", 100)} {
		valid[name] = true
		names = append(names, name)
	}
	awkward := []string{"a#b", "#", "a?b=1", "?", "a%20", "%", "%zz", "%2F", "a b", " ", "a+b", "a:b", "@a", "a;b", "a&b=c", `a"b`, `a\b`, "a[0]", "<a>", "a\nb", "日本語", "é", "🎉"}
	for _, owner := range append(owners, awkward...) {
		for _, name := range append(names, awkward...) {
			got := repoURL(owner + "/" + name)
			segments := repoPath.FindStringSubmatch(got)
			if segments == nil {
				t.Errorf("repoURL(%q) = %q", owner+"/"+name, got)
				continue
			}
			for i, want := range []string{owner, name} {
				back, err := url.PathUnescape(segments[i+1])
				if err != nil || back != want || valid[want] && segments[i+1] != want {
					t.Errorf("repoURL(%q) = %q, where %q does not stand for %q", owner+"/"+name, got, segments[i+1], want)
				}
			}
		}
	}
}

// The list is under the repository and asks for the largest page.
func TestListURLAsksForTheLargestPage(t *testing.T) {
	for _, repo := range repos {
		got, err := url.Parse(ListURL(repo))
		if err != nil || got.Scheme != "https" || got.Host != "api.github.com" || got.Path != "/repos/"+repo+"/releases" || got.RawQuery != "per_page=100" || got.Fragment != "" {
			t.Errorf("ListURL(%q) = %q", repo, got)
		}
	}
}

// A tag is one path segment under the repository that reads back as the tag,
// with nothing of it taken for a query or a fragment.
func TestTagURLHoldsTheTagAsOneSegment(t *testing.T) {
	for _, repo := range repos {
		for _, tag := range tags {
			got, err := url.Parse(TagURL(repo, tag))
			if err != nil {
				t.Fatalf("TagURL(%q, %q): %v", repo, tag, err)
			}
			escapedRepo, segment, ok := strings.Cut(strings.TrimPrefix(got.EscapedPath(), "/repos/"), "/releases/tags/")
			backRepo, repoErr := url.PathUnescape(escapedRepo)
			back, err := url.PathUnescape(segment)
			if got.Scheme != "https" || got.Host != "api.github.com" || !ok || repoErr != nil || backRepo != repo || err != nil || back != tag || strings.Contains(segment, "/") || got.RawQuery != "" || got.Fragment != "" {
				t.Errorf("TagURL(%q, %q) = %q", repo, tag, got)
			}
		}
	}
}

// The other spelling differs by one leading "v", and its other spelling is
// the tag again.
func TestAlternateTagAddsOrDropsOneV(t *testing.T) {
	for _, tag := range tags {
		other := AlternateTag(tag)
		if other != "v"+tag && tag != "v"+other {
			t.Errorf("AlternateTag(%q) = %q", tag, other)
		}
		if strings.HasPrefix(tag, "v") == (other == "v"+tag) {
			t.Errorf("AlternateTag(%q) = %q does not switch the v", tag, other)
		}
		if !strings.HasPrefix(tag, "vv") && AlternateTag(other) != tag {
			t.Errorf("AlternateTag(AlternateTag(%q)) = %q", tag, AlternateTag(other))
		}
	}
}

// releaseDocs are single releases as GitHub sends them, with what each is
// read as. A draft is not a release yet, and a release whose time does not
// parse is an error that names it.
var releaseDocs = []struct {
	data  string
	want  release.Release
	draft bool
	bad   bool
}{
	{data: `{"tag_name": "v2.2.12", "draft": false, "prerelease": false, "published_at": "2026-09-06T00:44:39Z", "created_at": "2020-01-01T00:00:00Z"}`,
		want: release.Release{Version: "v2.2.12", Published: time.Date(2026, 9, 6, 0, 44, 39, 0, time.UTC)}},
	{data: `{"tag_name": "v2.3.0-rc.1", "draft": false, "prerelease": true, "published_at": "2026-09-05T21:42:28Z"}`,
		want: release.Release{Version: "v2.3.0-rc.1", Published: time.Date(2026, 9, 5, 21, 42, 28, 0, time.UTC), Prerelease: true}},
	// The mark is the field, not the look of the tag.
	{data: `{"tag_name": "1.0-rc", "published_at": "2026-09-05T21:42:28Z"}`,
		want: release.Release{Version: "1.0-rc", Published: time.Date(2026, 9, 5, 21, 42, 28, 0, time.UTC)}},
	{data: `{"tag_name": "v2.2.13", "draft": true, "prerelease": false, "published_at": null}`, draft: true},
	{data: `{"tag_name": "v1", "published_at": "soon"}`, want: release.Release{Version: "v1"}, bad: true},
	{data: `{"tag_name": "v0", "published_at": ""}`, want: release.Release{Version: "v0"}, bad: true},
}

// Every page of up to three releases gives them in order without the drafts,
// or an error that names the first one that cannot be read.
func TestDecodeListGivesTheReleasesOfAPageInOrder(t *testing.T) {
	pages := [][]int{nil}
	frontier := pages
	for range 3 {
		var next [][]int
		for _, page := range frontier {
			for i := range releaseDocs {
				next = append(next, append(slices.Clone(page), i))
			}
		}
		pages = append(pages, next...)
		frontier = next
	}
	for _, page := range pages {
		var parts []string
		var want []release.Release
		bad := ""
		for _, i := range page {
			d := releaseDocs[i]
			parts = append(parts, d.data)
			switch {
			case d.bad && bad == "":
				bad = d.want.Version
			case !d.draft && !d.bad:
				want = append(want, d.want)
			}
		}
		data := "[" + strings.Join(parts, ",") + "]"
		got, err := DecodeList([]byte(data))
		if bad != "" {
			if err == nil || !strings.HasPrefix(err.Error(), "release "+bad+": ") || got != nil {
				t.Fatalf("DecodeList(%s) = %v, %v; want an error that names %s", data, got, err, bad)
			}
			continue
		}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("DecodeList(%s) = %v, %v; want %v", data, got, err, want)
		}
	}
}

// A release on its own is read as it is in a list.
func TestDecodeOneReadsAReleaseAsAListDoes(t *testing.T) {
	for _, d := range releaseDocs {
		if d.draft {
			continue
		}
		got, err := DecodeOne([]byte(d.data))
		if d.bad {
			if err == nil || !strings.HasPrefix(err.Error(), "release "+d.want.Version+": ") {
				t.Errorf("DecodeOne(%s) = %v, %v; want an error that names it", d.data, got, err)
			}
		} else if err != nil || got != d.want {
			t.Errorf("DecodeOne(%s) = %v, %v; want %v", d.data, got, err, d.want)
		}
	}
}

// anotherShape are documents that are neither a release nor a page of them.
// Each is an error that says what to do next.
var anotherShape = []string{"", "not json", "<!DOCTYPE html>", `"x"`, "1", `[1]`, `{"tag_name": 1}`}

func TestDecodeListRefusesAnotherDocument(t *testing.T) {
	for _, data := range append(slices.Clone(anotherShape), "{}", releaseDocs[0].data) {
		if got, err := DecodeList([]byte(data)); err == nil || !strings.HasSuffix(err.Error(), "; check the network, then retry") {
			t.Errorf("DecodeList(%s) = %v, %v; want an error with the next step", data, got, err)
		}
	}
}

func TestDecodeOneRefusesAnotherDocument(t *testing.T) {
	for _, data := range append(slices.Clone(anotherShape), "[]", "["+releaseDocs[0].data+"]") {
		if got, err := DecodeOne([]byte(data)); err == nil || !strings.HasSuffix(err.Error(), "; check the network, then retry") {
			t.Errorf("DecodeOne(%s) = %v, %v; want an error with the next step", data, got, err)
		}
	}
}

// A document with a time gives a release of its tag and its mark at that
// time, and one without is an error that names the tag.
func TestFromDocNeedsATime(t *testing.T) {
	want := time.Date(2026, 9, 6, 0, 44, 39, 0, time.UTC)
	for _, tag := range tags {
		for _, pre := range []bool{false, true} {
			for _, stamp := range []string{"2026-09-06T00:44:39Z", "2026-09-06T09:44:39+09:00"} {
				got, err := fromDoc(doc{TagName: tag, Prerelease: pre, PublishedAt: stamp})
				if err != nil || got.Version != tag || got.Prerelease != pre || !got.Published.Equal(want) || got.Yanked || got.Deprecated {
					t.Errorf("fromDoc(%q, %q) = %+v, %v", tag, stamp, got, err)
				}
			}
			for _, stamp := range []string{"", "soon", "2026-09-06"} {
				if got, err := fromDoc(doc{TagName: tag, Prerelease: pre, PublishedAt: stamp}); err == nil || !strings.HasPrefix(err.Error(), "release "+tag+": ") {
					t.Errorf("fromDoc(%q, %q) = %+v, %v; want an error", tag, stamp, got, err)
				}
			}
		}
	}
}

// errorBodies are bodies GitHub documents or sends with a 401 or a 403, one
// that stands for a page from something on the way, and whether each names
// the secondary limit.
var errorBodies = map[string]bool{
	"": false,
	"<html><title>403 Forbidden</title></html>":                                                                        false,
	`{"message": "Bad credentials", "documentation_url": "https://docs.github.com/rest", "status": "401"}`:             false,
	`{"message": "Resource protected by organization SAML enforcement."}`:                                              false,
	`{"message": "Repository access blocked", "block": {"reason": "tos"}}`:                                             false,
	`{"message": "You have exceeded a secondary rate limit. Please wait a few minutes before you try again."}`:         true,
	`{"message": "You have exceeded a secondary rate limit and have been temporarily blocked from content creation."}`: true,
}

// Only a body that names the secondary limit says it, in whatever case.
func TestSaysSecondaryLimitGoesByTheMessage(t *testing.T) {
	for body, want := range errorBodies {
		for _, b := range []string{body, strings.ToUpper(body)} {
			if got := saysSecondaryLimit([]byte(b)); got != want {
				t.Errorf("saysSecondaryLimit(%q) = %v, want %v", b, got, want)
			}
		}
	}
}

// A limit is a 429, or a 403 whose headers or message say so. It says the
// wait, and that a token raises the limit when there is none. Another 403 and
// a 401 point at the token when one was sent, and every other answer reads as
// it does for any registry.
func TestStatusErrorTellsALimitFromATokenWithoutAccess(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	epoch := func(d time.Duration) string { return strconv.FormatInt(now.Add(d).Unix(), 10) }
	others := map[int]string{
		400: "unexpected HTTP 400; retry once, and if it persists the registry is rejecting the request",
		401: "unexpected HTTP 401; retry once, and if it persists the registry is rejecting the request",
		403: "unexpected HTTP 403; retry once, and if it persists the registry is rejecting the request",
		451: "unexpected HTTP 451; retry once, and if it persists the registry is rejecting the request",
		500: "HTTP 500; the registry is failing, retry later",
		503: "HTTP 503; the registry is failing, retry later",
	}
	for _, status := range []int{400, 401, 403, 429, 451, 500, 503} {
		for _, after := range []string{"", "30", "Wed, 21 Oct 2026 07:28:00 GMT"} {
			for _, remaining := range []string{"", "0", "12"} {
				for _, reset := range []string{"", "soon", epoch(12 * time.Minute), epoch(-time.Minute)} {
					for body, secondary := range errorBodies {
						for _, haveToken := range []bool{false, true} {
							want := "rate limited; wait at least a minute"
							switch {
							case after == "30":
								want = "rate limited; retry after 30s"
							case remaining == "0" && reset == epoch(12*time.Minute):
								want = "rate limited for 12m"
							}
							if !haveToken {
								want += "; set GITHUB_TOKEN or run `gh auth login`"
							}
							switch {
							case status == 403 && (after != "" || remaining == "0" || secondary):
							case status == 403 && haveToken:
								want = "HTTP 403; the token may lack access to this repository"
							case status == 401 && haveToken:
								want = "HTTP 401; the token is not valid or has expired; replace it"
							case others[status] != "":
								want = others[status]
							}
							resp := fetch.Response{Status: status, Body: []byte(body), RetryAfter: after, RateLimitRemaining: remaining, RateLimitReset: reset}
							if got := StatusError(resp, haveToken, now).Error(); got != want {
								t.Errorf("StatusError(%+v, %v) with %q = %q, want %q", resp, haveToken, body, got, want)
							}
						}
					}
				}
			}
		}
	}
}

// eachAnswer calls check with body under every status, with a token and
// without, next to headers that say a limit lasts 12 minutes.
func eachAnswer(body string, check func(resp fetch.Response, haveToken bool, now time.Time)) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	reset := strconv.FormatInt(now.Add(12*time.Minute).Unix(), 10)
	for status := 100; status < 600; status++ {
		for _, haveToken := range []bool{false, true} {
			check(fetch.Response{Status: status, Body: []byte(body), RateLimitRemaining: "0", RateLimitReset: reset}, haveToken, now)
		}
	}
}

// limitLines are what a limit that lasts 12 minutes reads as, with a token
// and without.
var limitLines = map[bool]string{
	true:  "rate limited for 12m",
	false: "rate limited for 12m; set GITHUB_TOKEN or run `gh auth login`",
}

// The status alone says whether there is a repository: a 200 has one, even
// with no releases or only drafts on the page, a 404 has none, and any other
// is an error, whatever the body holds. Only the body of a 200 is read.
func TestReadPageGoesByTheStatus(t *testing.T) {
	first, draft := releaseDocs[0], releaseDocs[3]
	for _, body := range []struct {
		data string
		want []release.Release
		bad  bool
	}{
		{data: "[" + first.data + "]", want: []release.Release{first.want}},
		{data: "[" + draft.data + "]"},
		{data: "[]"},
		{data: `{"message": "Not Found"}`, bad: true},
		{data: "", bad: true},
	} {
		eachAnswer(body.data, func(resp fetch.Response, haveToken bool, now time.Time) {
			rs, found, err := readPage(resp, haveToken, now)
			if resp.Status == 200 && !body.bad {
				if err != nil || !found || !slices.Equal(rs, body.want) {
					t.Errorf("HTTP 200 with %q = %v, %v, %v; want %v", body.data, rs, found, err, body.want)
				}
				return
			}
			if rs != nil || (err == nil) != (resp.Status == 404) || resp.Status != 200 && found {
				t.Errorf("HTTP %d with %q = %v, %v, %v", resp.Status, body.data, rs, found, err)
			}
			if resp.Status == 429 && (err == nil || err.Error() != limitLines[haveToken]) {
				t.Errorf("HTTP 429, token %v: err = %v, want %q", haveToken, err, limitLines[haveToken])
			}
		})
	}
}

// The status alone says whether a release is attached to the tag: a 200 is
// the release, a 404 is none, and any other is an error, whatever the body
// holds. Only the body of a 200 is read.
func TestReadOneGoesByTheStatus(t *testing.T) {
	for _, body := range []struct {
		data string
		want release.Release
		bad  bool
	}{
		{data: releaseDocs[0].data, want: releaseDocs[0].want},
		{data: releaseDocs[1].data, want: releaseDocs[1].want},
		{data: releaseDocs[4].data, bad: true},
		{data: "[]", bad: true},
		{data: "", bad: true},
	} {
		eachAnswer(body.data, func(resp fetch.Response, haveToken bool, now time.Time) {
			r, found, err := readOne(resp, haveToken, now)
			if resp.Status == 200 && !body.bad {
				if err != nil || !found || r != body.want {
					t.Errorf("HTTP 200 with %q = %v, %v, %v; want %v", body.data, r, found, err, body.want)
				}
				return
			}
			if r != (release.Release{}) || (err == nil) != (resp.Status == 404) || resp.Status != 200 && found {
				t.Errorf("HTTP %d with %q = %v, %v, %v", resp.Status, body.data, r, found, err)
			}
			if resp.Status == 429 && (err == nil || err.Error() != limitLines[haveToken]) {
				t.Errorf("HTTP 429, token %v: err = %v, want %q", haveToken, err, limitLines[haveToken])
			}
		})
	}
}

// Every request asks for the same version of the API, and carries the token
// only when there is one.
func TestHeadersCarryTheTokenWhenThereIsOne(t *testing.T) {
	for _, token := range []string{"", "tok", "ghp_a b"} {
		want := map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"}
		if token != "" {
			want["Authorization"] = "Bearer " + token
		}
		if got := Headers(token); !maps.Equal(got, want) {
			t.Errorf("Headers(%q) = %v, want %v", token, got, want)
		}
	}
}
