package github

import (
	"maps"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

func TestRepoURL(t *testing.T) {
	for _, tt := range []struct{ repo, want string }{
		// An owner is letters, digits, and hyphens; a repository can have
		// dots and underscores as well.
		{"cli/cli", "https://api.github.com/repos/cli/cli"},
		{"Astral-SH/uv", "https://api.github.com/repos/Astral-SH/uv"},
		{"0/.github", "https://api.github.com/repos/0/.github"},
		{"a/b.c-d_e", "https://api.github.com/repos/a/b.c-d_e"},
		// What GitHub cannot have is asked for whole.
		{"cli/cli#x", "https://api.github.com/repos/cli/cli%23x"},
		{"c#li/cli", "https://api.github.com/repos/c%23li/cli"},
		{"cli/cli?x=1", "https://api.github.com/repos/cli/cli%3Fx=1"},
		{"cli/cli%2F", "https://api.github.com/repos/cli/cli%252F"},
		{"cli/%zz", "https://api.github.com/repos/cli/%25zz"},
		{"a b/c", "https://api.github.com/repos/a%20b/c"},
		{"cli/é", "https://api.github.com/repos/cli/%C3%A9"},
		{"a\n/b", "https://api.github.com/repos/a%0A/b"},
		{"", "https://api.github.com/repos/"},
	} {
		if got := repoURL(tt.repo); got != tt.want {
			t.Errorf("repoURL(%q) = %q, want %q", tt.repo, got, tt.want)
		}
	}
}

func TestListURL(t *testing.T) {
	for _, tt := range []struct{ repo, want string }{
		{"cli/cli", "https://api.github.com/repos/cli/cli/releases?per_page=100"},
		{"cli/cli?x=1#y", "https://api.github.com/repos/cli/cli%3Fx=1%23y/releases?per_page=100"},
	} {
		if got := ListURL(tt.repo); got != tt.want {
			t.Errorf("ListURL(%q) = %q, want %q", tt.repo, got, tt.want)
		}
	}
}

func TestTagURL(t *testing.T) {
	for _, tt := range []struct{ repo, tag, want string }{
		{"cli/cli", "v2.0.0", "https://api.github.com/repos/cli/cli/releases/tags/v2.0.0"},
		{"o/r", "@scope/pkg@1.0.0", "https://api.github.com/repos/o/r/releases/tags/@scope%2Fpkg@1.0.0"},
		{"o/r", "release/1.0", "https://api.github.com/repos/o/r/releases/tags/release%2F1.0"},
		{"o/r", "v1#x", "https://api.github.com/repos/o/r/releases/tags/v1%23x"},
		{"o/r", "v1?per_page=1", "https://api.github.com/repos/o/r/releases/tags/v1%3Fper_page=1"},
		{"o/r", "v1%20", "https://api.github.com/repos/o/r/releases/tags/v1%2520"},
		{"o/r", "a b+c", "https://api.github.com/repos/o/r/releases/tags/a%20b+c"},
		{"o/r", "版", "https://api.github.com/repos/o/r/releases/tags/%E7%89%88"},
		{"o/r#x", "v1", "https://api.github.com/repos/o/r%23x/releases/tags/v1"},
	} {
		if got := TagURL(tt.repo, tt.tag); got != tt.want {
			t.Errorf("TagURL(%q, %q) = %q, want %q", tt.repo, tt.tag, got, tt.want)
		}
	}
}

func TestAlternateTag(t *testing.T) {
	for _, tt := range []struct{ tag, want string }{
		{"2.2.12", "v2.2.12"},
		{"v2.2.12", "2.2.12"},
		{"vv1", "v1"},
		{"V1", "vV1"},
		{"release/v1", "vrelease/v1"},
		{"v", ""},
		{"", "v"},
	} {
		if got := AlternateTag(tt.tag); got != tt.want {
			t.Errorf("AlternateTag(%q) = %q, want %q", tt.tag, got, tt.want)
		}
	}
}

func TestTagURLs(t *testing.T) {
	for _, tt := range []struct {
		repo, tag string
		want      []string
	}{
		{"o/r", "1.2.3", []string{"https://api.github.com/repos/o/r/releases/tags/1.2.3", "https://api.github.com/repos/o/r/releases/tags/v1.2.3"}},
		{"o/r", "v1.2.3", []string{"https://api.github.com/repos/o/r/releases/tags/v1.2.3", "https://api.github.com/repos/o/r/releases/tags/1.2.3"}},
		{"o/r", "a/b#c", []string{"https://api.github.com/repos/o/r/releases/tags/a%2Fb%23c", "https://api.github.com/repos/o/r/releases/tags/va%2Fb%23c"}},
	} {
		if got := tagURLs(tt.repo, tt.tag); !slices.Equal(got, tt.want) {
			t.Errorf("tagURLs(%q, %q) = %q, want %q", tt.repo, tt.tag, got, tt.want)
		}
	}
}

func TestHasToken(t *testing.T) {
	for _, tt := range []struct {
		token string
		want  bool
	}{
		{"", false},
		{"gho_abc", true},
	} {
		if got := HasToken(tt.token); got != tt.want {
			t.Errorf("HasToken(%q) = %v, want %v", tt.token, got, tt.want)
		}
	}
}

func TestTokenInEnv(t *testing.T) {
	for _, tt := range []struct{ githubToken, ghToken, want string }{
		{"a", "b", "a"},
		{"a", "", "a"},
		{"", "b", "b"},
		{"", "", ""},
	} {
		if got := tokenInEnv(tt.githubToken, tt.ghToken); got != tt.want {
			t.Errorf("tokenInEnv(%q, %q) = %q, want %q", tt.githubToken, tt.ghToken, got, tt.want)
		}
	}
}

func TestTokenOfGh(t *testing.T) {
	for _, tt := range []struct {
		printed string
		err     error
		want    string
	}{
		{"gho_abc\n", nil, "gho_abc"},
		{"gho_abc\r\n", nil, "gho_abc"},
		{"gho_abc", nil, "gho_abc"},
		{"", nil, ""},
		// Not installed, or not logged in.
		{"", exec.ErrNotFound, ""},
		{"gho_abc\n", &exec.ExitError{}, ""},
	} {
		if got := tokenOfGh(tt.printed, tt.err); got != tt.want {
			t.Errorf("tokenOfGh(%q, %v) = %q, want %q", tt.printed, tt.err, got, tt.want)
		}
	}
}

var (
	now      = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC) // 1788868800
	v2212    = release.Release{Version: "v2.2.12", Published: time.Date(2026, 9, 6, 0, 44, 39, 0, time.UTC)}
	v230rc1  = release.Release{Version: "v2.3.0-rc.1", Published: time.Date(2026, 9, 5, 21, 42, 28, 0, time.UTC), Prerelease: true}
	theLimit = []byte(`{"message": "You have exceeded a secondary rate limit. Please wait a few minutes before you try again."}`)
)

// The status alone says whether there is a repository. Only the body of a 200
// is read.
func TestReadPage(t *testing.T) {
	for _, tt := range []struct {
		resp      fetch.Response
		haveToken bool
		now       time.Time
		want      []release.Release
		found     bool
	}{
		{fetch.Response{Status: 200, Body: []byte(`[{"tag_name": "v2.2.12", "published_at": "2026-09-06T00:44:39Z"}]`)}, true, now, []release.Release{v2212}, true},
		{fetch.Response{Status: 200, Body: []byte(`[]`)}, false, now, nil, true},
		{fetch.Response{Status: 200, Body: []byte(`[{"tag_name": "v3", "draft": true, "published_at": null}]`)}, true, now, nil, true},
		{fetch.Response{Status: 404, Body: []byte(`{"message": "Not Found"}`)}, false, now, nil, false},
		{fetch.Response{Status: 404, Body: []byte(`[{"tag_name": "v2.2.12", "published_at": "2026-09-06T00:44:39Z"}]`)}, true, now, nil, false},
	} {
		if got, found, err := readPage(tt.resp, tt.haveToken, tt.now); err != nil || found != tt.found || !slices.Equal(got, tt.want) {
			t.Errorf("readPage(%d %s) = %v, %v, %v; want %v, %v", tt.resp.Status, tt.resp.Body, got, found, err, tt.want, tt.found)
		}
	}
}

func TestReadPageRefuses(t *testing.T) {
	for _, tt := range []struct {
		resp      fetch.Response
		haveToken bool
		now       time.Time
		want      string
	}{
		{fetch.Response{Status: 200, Body: []byte(`<html>`)}, true, now, "HTTP 200 without the registry's document: invalid character '<' looking for beginning of value; check the network, then retry"},
		{fetch.Response{Status: 401}, true, now, "HTTP 401; the token is not valid or has expired; replace it"},
		{fetch.Response{Status: 503}, false, now, "HTTP 503; the registry is failing, retry later"},
		{fetch.Response{Status: 403, RateLimitRemaining: "0", RateLimitReset: "1788869520"}, false, now, "rate limited for 12m; set GITHUB_TOKEN or run `gh auth login`"},
		{fetch.Response{Status: 204}, false, now, "unexpected HTTP 204; retry once, and if it persists the registry is rejecting the request"},
	} {
		if got, _, err := readPage(tt.resp, tt.haveToken, tt.now); got != nil || err == nil || err.Error() != tt.want {
			t.Errorf("readPage(%+v) = %v, %v; want %q", tt.resp, got, err, tt.want)
		}
	}
}

// GitHub answers 404 both for a tag without a release and for a repository
// that is not there.
func TestReadOne(t *testing.T) {
	for _, tt := range []struct {
		resp      fetch.Response
		haveToken bool
		now       time.Time
		want      release.Release
		found     bool
	}{
		{fetch.Response{Status: 200, Body: []byte(`{"tag_name": "v2.2.12", "published_at": "2026-09-06T00:44:39Z"}`)}, true, now, v2212, true},
		{fetch.Response{Status: 404, Body: []byte(`{"message": "Not Found"}`)}, false, now, release.Release{}, false},
		{fetch.Response{Status: 404, Body: []byte(`{"tag_name": "v2.2.12", "published_at": "2026-09-06T00:44:39Z"}`)}, true, now, release.Release{}, false},
	} {
		if got, found, err := readOne(tt.resp, tt.haveToken, tt.now); err != nil || found != tt.found || got != tt.want {
			t.Errorf("readOne(%d %s) = %v, %v, %v; want %v, %v", tt.resp.Status, tt.resp.Body, got, found, err, tt.want, tt.found)
		}
	}
}

func TestReadOneRefuses(t *testing.T) {
	for _, tt := range []struct {
		resp      fetch.Response
		haveToken bool
		now       time.Time
		want      string
	}{
		{fetch.Response{Status: 200, Body: []byte(``)}, true, now, "HTTP 200 without the registry's document: unexpected end of JSON input; check the network, then retry"},
		{fetch.Response{Status: 403}, true, now, "HTTP 403; the token may lack access to this repository"},
		{fetch.Response{Status: 500}, false, now, "HTTP 500; the registry is failing, retry later"},
		{fetch.Response{Status: 429, RateLimitRemaining: "0", RateLimitReset: "1788869520"}, true, now, "rate limited for 12m"},
	} {
		if got, _, err := readOne(tt.resp, tt.haveToken, tt.now); got != (release.Release{}) || err == nil || err.Error() != tt.want {
			t.Errorf("readOne(%+v) = %v, %v; want %q", tt.resp, got, err, tt.want)
		}
	}
}

func TestDecodeList(t *testing.T) {
	for _, tt := range []struct {
		data []byte
		want []release.Release
	}{
		{[]byte(`[]`), nil},
		// In the order GitHub gives them, without the draft.
		{
			[]byte(`[
				{"tag_name": "v2.3.0-rc.1", "draft": false, "prerelease": true, "created_at": "2020-01-01T00:00:00Z", "published_at": "2026-09-05T21:42:28Z"},
				{"tag_name": "v2.2.13", "draft": true, "prerelease": false, "created_at": "2026-09-07T00:00:00Z", "published_at": null},
				{"tag_name": "v2.2.12", "draft": false, "prerelease": false, "created_at": "2020-01-01T00:00:00Z", "published_at": "2026-09-06T00:44:39Z"}
			]`),
			[]release.Release{v230rc1, v2212},
		},
	} {
		if got, err := DecodeList(tt.data); err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("DecodeList(%s) = %v, %v; want %v", tt.data, got, err, tt.want)
		}
	}
}

func TestDecodeListRefuses(t *testing.T) {
	for _, tt := range []struct {
		data []byte
		want string
	}{
		{nil, "HTTP 200 without the registry's document: unexpected end of JSON input; check the network, then retry"},
		{[]byte(`<!DOCTYPE html>`), "HTTP 200 without the registry's document: invalid character '<' looking for beginning of value; check the network, then retry"},
		{[]byte(`{"message": "x"}`), "HTTP 200 without the registry's document: json: cannot unmarshal object into Go value of type []github.doc; check the network, then retry"},
		// The first release that cannot be read is the one named.
		{
			[]byte(`[{"tag_name": "v3", "published_at": "2026-09-06T00:44:39Z"}, {"tag_name": "v2", "published_at": null}, {"tag_name": "v1", "published_at": "soon"}]`),
			`release v2: parsing time "" as "2006-01-02T15:04:05Z07:00": cannot parse "" as "2006"`,
		},
	} {
		if got, err := DecodeList(tt.data); got != nil || err == nil || err.Error() != tt.want {
			t.Errorf("DecodeList(%s) = %v, %v; want %q", tt.data, got, err, tt.want)
		}
	}
}

func TestDecodeOne(t *testing.T) {
	for _, tt := range []struct {
		data []byte
		want release.Release
	}{
		{[]byte(`{"tag_name": "v2.2.12", "draft": false, "prerelease": false, "created_at": "2020-01-01T00:00:00Z", "published_at": "2026-09-06T00:44:39Z"}`), v2212},
		{[]byte(`{"tag_name": "v2.3.0-rc.1", "draft": false, "prerelease": true, "published_at": "2026-09-05T21:42:28Z"}`), v230rc1},
	} {
		if got, err := DecodeOne(tt.data); err != nil || got != tt.want {
			t.Errorf("DecodeOne(%s) = %v, %v; want %v", tt.data, got, err, tt.want)
		}
	}
}

func TestDecodeOneRefuses(t *testing.T) {
	for _, tt := range []struct {
		data []byte
		want string
	}{
		{nil, "HTTP 200 without the registry's document: unexpected end of JSON input; check the network, then retry"},
		{[]byte(`not json`), "HTTP 200 without the registry's document: invalid character 'o' in literal null (expecting 'u'); check the network, then retry"},
		{[]byte(`[]`), "HTTP 200 without the registry's document: json: cannot unmarshal array into Go value of type github.doc; check the network, then retry"},
		{[]byte(`{"tag_name": "v1", "published_at": "soon"}`), `release v1: parsing time "soon" as "2006-01-02T15:04:05Z07:00": cannot parse "soon" as "2006"`},
	} {
		if got, err := DecodeOne(tt.data); got != (release.Release{}) || err == nil || err.Error() != tt.want {
			t.Errorf("DecodeOne(%s) = %v, %v; want %q", tt.data, got, err, tt.want)
		}
	}
}

func TestFromDoc(t *testing.T) {
	for _, tt := range []struct {
		doc  doc
		want release.Release
	}{
		{doc{TagName: "v2.2.12", PublishedAt: "2026-09-06T00:44:39Z"}, v2212},
		{doc{TagName: "v2.3.0-rc.1", Prerelease: true, PublishedAt: "2026-09-05T21:42:28Z"}, v230rc1},
		// The mark is the field, not the look of the tag.
		{doc{TagName: "v2.3.0-rc.1", PublishedAt: "2026-09-05T21:42:28Z"}, release.Release{Version: "v2.3.0-rc.1", Published: time.Date(2026, 9, 5, 21, 42, 28, 0, time.UTC)}},
		{doc{TagName: "v2.2.12", PublishedAt: "2026-09-06T09:44:39+09:00"}, v2212},
		{doc{PublishedAt: "2026-09-06T00:44:39Z"}, release.Release{Published: time.Date(2026, 9, 6, 0, 44, 39, 0, time.UTC)}},
	} {
		if got, err := fromDoc(tt.doc); err != nil || got != tt.want {
			t.Errorf("fromDoc(%+v) = %v, %v; want %v", tt.doc, got, err, tt.want)
		}
	}
}

func TestFromDocRefuses(t *testing.T) {
	for _, tt := range []struct {
		doc  doc
		want string
	}{
		{doc{TagName: "v1"}, `release v1: parsing time "" as "2006-01-02T15:04:05Z07:00": cannot parse "" as "2006"`},
		{doc{TagName: "v1", PublishedAt: "2026-09-06"}, `release v1: parsing time "2026-09-06" as "2006-01-02T15:04:05Z07:00": cannot parse "" as "T"`},
		{doc{TagName: "v1", PublishedAt: "2026-02-30T00:00:00Z"}, `release v1: parsing time "2026-02-30T00:00:00Z": day out of range`},
	} {
		if got, err := fromDoc(tt.doc); got != (release.Release{}) || err == nil || err.Error() != tt.want {
			t.Errorf("fromDoc(%+v) = %v, %v; want %q", tt.doc, got, err, tt.want)
		}
	}
}

func TestStatusError(t *testing.T) {
	for _, tt := range []struct {
		resp      fetch.Response
		haveToken bool
		now       time.Time
		want      string
	}{
		// A limit, by the status, a header, or the message.
		{fetch.Response{Status: 429}, true, now, "rate limited; wait at least a minute"},
		{fetch.Response{Status: 429, RetryAfter: "30"}, false, now, "rate limited; retry after 30s; set GITHUB_TOKEN or run `gh auth login`"},
		{fetch.Response{Status: 403, RateLimitRemaining: "0", RateLimitReset: "1788869520"}, true, now, "rate limited for 12m"},
		{fetch.Response{Status: 403, RateLimitRemaining: "0", RateLimitReset: "1788869520"}, false, now, "rate limited for 12m; set GITHUB_TOKEN or run `gh auth login`"},
		{fetch.Response{Status: 403, RateLimitRemaining: "57", RetryAfter: "60"}, true, now, "rate limited; retry after 60s"},
		{fetch.Response{Status: 403, RateLimitRemaining: "57", Body: theLimit}, true, now, "rate limited; wait at least a minute"},
		// A 403 or a 401 that is about the token, or not when there is none.
		{fetch.Response{Status: 403, RateLimitRemaining: "57", Body: []byte(`{"message": "Resource protected by organization SAML enforcement."}`)}, true, now, "HTTP 403; the token may lack access to this repository"},
		{fetch.Response{Status: 403, Body: []byte(`{"message": "Repository access blocked"}`)}, false, now, "unexpected HTTP 403; retry once, and if it persists the registry is rejecting the request"},
		{fetch.Response{Status: 401, Body: []byte(`{"message": "Bad credentials"}`)}, true, now, "HTTP 401; the token is not valid or has expired; replace it"},
		{fetch.Response{Status: 401, RateLimitRemaining: "0", RetryAfter: "30", Body: theLimit}, true, now, "HTTP 401; the token is not valid or has expired; replace it"},
		{fetch.Response{Status: 401}, false, now, "unexpected HTTP 401; retry once, and if it persists the registry is rejecting the request"},
		// The rest is as for any registry.
		{fetch.Response{Status: 451}, true, now, "unexpected HTTP 451; retry once, and if it persists the registry is rejecting the request"},
		{fetch.Response{Status: 502, RateLimitRemaining: "0"}, true, now, "HTTP 502; the registry is failing, retry later"},
	} {
		if got := StatusError(tt.resp, tt.haveToken, tt.now); got.Error() != tt.want {
			t.Errorf("StatusError(%+v, %v) = %q, want %q", tt.resp, tt.haveToken, got, tt.want)
		}
	}
}

func TestSaysSecondaryLimit(t *testing.T) {
	for _, tt := range []struct {
		body []byte
		want bool
	}{
		{theLimit, true},
		{[]byte(`{"message": "You have exceeded a secondary rate limit and have been temporarily blocked from content creation."}`), true},
		{[]byte(`SECONDARY RATE LIMIT`), true},
		{[]byte(`{"message": "API rate limit exceeded for 203.0.113.1."}`), false},
		{[]byte(`{"message": "Bad credentials"}`), false},
		{[]byte(`<html><title>403 Forbidden</title></html>`), false},
		{[]byte("\xff\x00"), false},
		{nil, false},
	} {
		if got := saysSecondaryLimit(tt.body); got != tt.want {
			t.Errorf("saysSecondaryLimit(%q) = %v, want %v", tt.body, got, tt.want)
		}
	}
}

func TestHeaders(t *testing.T) {
	for _, tt := range []struct {
		token string
		want  map[string]string
	}{
		{"", map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"}},
		{"gho_abc", map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28", "Authorization": "Bearer gho_abc"}},
	} {
		if got := Headers(tt.token); !maps.Equal(got, tt.want) {
			t.Errorf("Headers(%q) = %v, want %v", tt.token, got, tt.want)
		}
	}
}
