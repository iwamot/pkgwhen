// Package npm reads the npm registry's packument.
//
// The full packument is fetched, not the abbreviated one, because only the
// full one carries the time map that holds each version's publish date.
// Versions are the keys of "versions"; the time map also holds "created",
// "modified", and unpublished versions, which are not versions to list, and
// under "unpublished" an object that says when the whole package was.
package npm

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

type packument struct {
	Versions map[string]struct {
		// A string with the notice when deprecated. npm writes "" to
		// undeprecate, and some old documents carry a boolean.
		Deprecated json.RawMessage `json:"deprecated"`
	} `json:"versions"`
	Time map[string]json.RawMessage `json:"time"`
}

// URL is the packument endpoint. A scoped name keeps its "@" and has its
// "/" encoded, which is the form the registry documents. The rest is escaped
// with it, because a "#" or a "?" would otherwise end the path and ask for a
// shorter name that may exist.
func URL(name string) string {
	return "https://registry.npmjs.org/" + url.PathEscape(name)
}

// readPackument turns the answer for a package into releases. found is false
// when the registry has no such package. One that was unpublished whole still
// has a document, with no versions in it, and npm answers for it as it does
// for a package that never was.
func readPackument(resp fetch.Response, now time.Time) (rs []release.Release, found bool, err error) {
	switch resp.Status {
	case 200:
		return Decode(resp.Body)
	case 404:
		return nil, false, nil
	default:
		return nil, false, fetch.StatusError(resp, now)
	}
}

// Decode turns the packument into releases. A version missing from the
// time map, or null in it, has no known publish date and is left out. The rest
// are in order of their text, so that the same document always gives the same
// answer. published is false when the package was unpublished and nothing has
// been published since.
func Decode(data []byte) (out []release.Release, published bool, err error) {
	var p packument
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, false, fetch.NotTheDocument(err)
	}
	if _, gone := p.Time["unpublished"]; gone && len(p.Versions) == 0 {
		return nil, false, nil
	}
	for _, v := range slices.Sorted(maps.Keys(p.Versions)) {
		stamp, ok := p.Time[v]
		if !ok || string(stamp) == "null" {
			continue
		}
		var t time.Time
		if err := json.Unmarshal(stamp, &t); err != nil {
			return nil, false, fmt.Errorf("version %s: %w", v, err)
		}
		out = append(out, release.Release{
			Version:    v,
			Published:  t.UTC(),
			Deprecated: isDeprecated(p.Versions[v].Deprecated),
			Prerelease: IsPrerelease(v),
		})
	}
	return out, true, nil
}

func isDeprecated(raw json.RawMessage) bool {
	switch s := string(raw); s {
	case "", `""`, "false", "null":
		return false
	default:
		return true
	}
}

// IsPrerelease reports whether v carries a semver prerelease part. Build
// metadata after "+" is not one, and may itself contain "-".
func IsPrerelease(v string) bool {
	core, _, _ := strings.Cut(v, "+")
	return strings.Contains(core, "-")
}
