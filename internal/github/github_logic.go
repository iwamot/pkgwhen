// Package github reads GitHub Releases through the REST API.
//
// A release's date is published_at, which is what Renovate uses and which
// can trail created_at by the time it took to finish the draft. Drafts are
// visible only with a token and have no published_at, so they are dropped.
package github

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

type doc struct {
	TagName     string `json:"tag_name"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
}

// PerPage is the largest page the releases endpoint serves.
const PerPage = 100

// repoURL is the endpoint of the repository, given as OWNER/REPO. Both parts
// are escaped and the "/" between them is kept: a "#" or a "?" would
// otherwise end the path and ask for the repository itself, not its releases.
func repoURL(repo string) string {
	u := url.URL{Scheme: "https", Host: "api.github.com", Path: "/repos/" + repo}
	return u.String()
}

// ListURL is the first page of the releases endpoint.
func ListURL(repo string) string {
	return fmt.Sprintf("%s/releases?per_page=%d", repoURL(repo), PerPage)
}

// TagURL is the endpoint for the release attached to one tag. The tag is
// escaped as one path segment: a "#" would otherwise end the path and ask
// for a shorter tag that may exist, and a "%" would be decoded into another
// name. GitHub resolves a "/" in the tag escaped or not.
func TagURL(repo, tag string) string {
	return fmt.Sprintf("%s/releases/tags/%s", repoURL(repo), url.PathEscape(tag))
}

// AlternateTag is the other spelling of a version: with a leading "v" when
// it has none, without it when it has one. Release tags are usually v1.2.3
// while the argument is usually 1.2.3.
func AlternateTag(v string) string {
	if strings.HasPrefix(v, "v") {
		return v[1:]
	}
	return "v" + v
}

// tagURLs are the endpoints to ask for tag, in order: as it is spelled, then
// under its other spelling.
func tagURLs(repo, tag string) []string {
	return []string{TagURL(repo, tag), TagURL(repo, AlternateTag(tag))}
}

// HasToken reports whether what Token returned is a token.
func HasToken(token string) bool { return token != "" }

// tokenInEnv is the token in the environment: the value of GITHUB_TOKEN, else
// that of GH_TOKEN, else "".
func tokenInEnv(githubToken, ghToken string) string {
	return cmp.Or(githubToken, ghToken)
}

// tokenOfGh is the token gh printed, or "" when it ended with err: gh is not
// installed, or is not logged in.
func tokenOfGh(printed string, err error) string {
	if err != nil {
		return ""
	}
	return strings.TrimSpace(printed)
}

// readPage turns the answer for one page of releases into releases. found is
// false when the repository does not exist, or the token cannot see it.
func readPage(resp fetch.Response, haveToken bool, now time.Time) (rs []release.Release, found bool, err error) {
	switch resp.Status {
	case 200:
		rs, err = DecodeList(resp.Body)
		return rs, true, err
	case 404:
		return nil, false, nil
	default:
		return nil, false, StatusError(resp, haveToken, now)
	}
}

// readOne turns the answer for one tag into its release. found is false when
// no release is attached to the tag, or the repository is not visible: GitHub
// answers both with the same 404.
func readOne(resp fetch.Response, haveToken bool, now time.Time) (r release.Release, found bool, err error) {
	switch resp.Status {
	case 200:
		r, err = DecodeOne(resp.Body)
		return r, true, err
	case 404:
		return release.Release{}, false, nil
	default:
		return release.Release{}, false, StatusError(resp, haveToken, now)
	}
}

// DecodeList turns one page of releases into Release values, dropping drafts.
func DecodeList(data []byte) ([]release.Release, error) {
	var docs []doc
	if err := json.Unmarshal(data, &docs); err != nil {
		return nil, fetch.NotTheDocument(err)
	}
	var out []release.Release
	for _, d := range docs {
		if d.Draft {
			continue
		}
		r, err := fromDoc(d)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// DecodeOne turns a single release document into a Release.
func DecodeOne(data []byte) (release.Release, error) {
	var d doc
	if err := json.Unmarshal(data, &d); err != nil {
		return release.Release{}, fetch.NotTheDocument(err)
	}
	return fromDoc(d)
}

func fromDoc(d doc) (release.Release, error) {
	t, err := time.Parse(time.RFC3339, d.PublishedAt)
	if err != nil {
		return release.Release{}, fmt.Errorf("release %s: %w", d.TagName, err)
	}
	return release.Release{Version: d.TagName, Published: t.UTC(), Prerelease: d.Prerelease}, nil
}

// StatusError describes a response that is neither the document nor a 404.
// A 429 is always a rate limit; a 403 is one only when a header or the
// message says so, because GitHub answers 403 for a token that lacks access
// as well. That other 403 is what a scope, an unapproved SSO session, or an
// IP allow list looks like, and all three are answered at the token, so the
// message says to look there. A 401 is a token that expired or was revoked,
// which GitHub refuses even for a public repository. With no token sent,
// neither is about one, and both read as they do for any registry.
func StatusError(resp fetch.Response, haveToken bool, now time.Time) error {
	limited := resp.Status == 429 ||
		(resp.Status == 403 && (resp.RetryAfter != "" || resp.RateLimitRemaining == "0" || saysSecondaryLimit(resp.Body)))
	if !limited {
		switch {
		case haveToken && resp.Status == 403:
			return errors.New("HTTP 403; the token may lack access to this repository")
		case haveToken && resp.Status == 401:
			return errors.New("HTTP 401; the token is not valid or has expired; replace it")
		}
		return fetch.StatusError(resp, now)
	}
	msg := fetch.RateLimited(resp, now)
	if !haveToken {
		msg += "; set GITHUB_TOKEN or run `gh auth login`"
	}
	return errors.New(msg)
}

// saysSecondaryLimit reports whether the body of a 403 names the secondary
// rate limit. GitHub documents the message as the one sign that is always
// there: Retry-After may be missing, and the remaining count is of the
// primary limit.
func saysSecondaryLimit(body []byte) bool {
	return strings.Contains(strings.ToLower(string(body)), "secondary rate limit")
}

// Headers builds the request headers, adding the token when there is one.
func Headers(token string) map[string]string {
	h := map[string]string{
		"Accept":               "application/vnd.github+json",
		"X-GitHub-Api-Version": "2022-11-28",
	}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return h
}
