package pypi

import (
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

// List fetches every version of name, and whether the project is archived.
// found is false when PyPI has no such project.
func List(name string) (rs []release.Release, archived, found bool, err error) {
	resp, err := fetch.Get(IndexURL(name), map[string]string{"Accept": "application/vnd.pypi.simple.v1+json"})
	if err != nil {
		return nil, false, false, err
	}
	return readIndex(name, resp, time.Now().UTC())
}
