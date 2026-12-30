package github

import (
	"os"
	"os/exec"
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

// Token returns a GitHub token from GITHUB_TOKEN or GH_TOKEN, else from
// `gh auth token`, else "". Without one the API allows 60 requests an hour
// and hides draft releases, which is enough for a public repository.
func Token() string {
	if token := tokenInEnv(os.Getenv("GITHUB_TOKEN"), os.Getenv("GH_TOKEN")); token != "" {
		return token
	}
	// Without the host, gh answers for its default one, which is a GitHub
	// Enterprise server where GH_HOST names it or it is the only one logged
	// in to, and its token would be sent to github.com.
	out, err := exec.Command("gh", "auth", "token", "--hostname", "github.com").Output()
	return tokenOfGh(string(out), err)
}

// List fetches every release of repo, reading page after page to the last.
// found is false when the repository does not exist, or is private and the
// token cannot see it.
func List(repo, token string) (rs []release.Release, found bool, err error) {
	for url := ListURL(repo); url != ""; {
		page, next, found, err := getPage(url, token)
		if err != nil || !found {
			return nil, false, err
		}
		rs = append(rs, page...)
		url = next
	}
	return rs, true, nil
}

// FirstPage fetches the first page of releases of repo, the newest created,
// as GitHub orders them. found is as for List.
func FirstPage(repo, token string) (rs []release.Release, found bool, err error) {
	rs, _, found, err = getPage(ListURL(repo), token)
	return rs, found, err
}

// getPage fetches the page of releases at url. next is the URL of the page
// after it, or "" for the last one.
func getPage(url, token string) (rs []release.Release, next string, found bool, err error) {
	resp, err := fetch.Get(url, Headers(token))
	if err != nil {
		return nil, "", false, err
	}
	rs, found, err = readPage(resp, HasToken(token), time.Now().UTC())
	return rs, resp.Next, found, err
}

// One fetches the release attached to tag, trying the other spelling of
// the version ("v1.2.3" for "1.2.3", and the reverse) when the first is not
// found. found is false when neither exists.
func One(repo, tag, token string) (r release.Release, found bool, err error) {
	for _, url := range tagURLs(repo, tag) {
		resp, err := fetch.Get(url, Headers(token))
		if err != nil {
			return release.Release{}, false, err
		}
		r, found, err := readOne(resp, HasToken(token), time.Now().UTC())
		if err != nil || found {
			return r, found, err
		}
	}
	return release.Release{}, false, nil
}
