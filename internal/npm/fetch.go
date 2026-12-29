package npm

import (
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

// List fetches every version of name. found is false when the registry has
// no such package.
func List(name string) (rs []release.Release, found bool, err error) {
	resp, err := fetch.Get(URL(name), nil)
	if err != nil {
		return nil, false, err
	}
	return readPackument(resp, time.Now().UTC())
}
