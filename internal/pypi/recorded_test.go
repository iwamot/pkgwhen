package pypi

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/iwamot/pkgwhen/internal/release"
)

// unlikePackaging are the versions uv reads and packaging does not, for the
// dash in them, as in docutils-0.15.1-post1.tar.gz.
var unlikePackaging = map[string]bool{
	"docutils 0.15.1.post1": true,
	"mercurial 3.3rc0":      true,
	"mercurial 3.4rc0":      true,
}

// TestDecodeIndexAgreesWithPackaging holds what is read from real projects
// to what packaging, the library behind pip, read from the same files. Each
// document keeps up to two files of every kind of name the project has. A
// source distribution in a format packaging leaves to others, such as
// .tar.bz2, was handed to it as a .tar.gz.
func TestDecodeIndexAgreesWithPackaging(t *testing.T) {
	data, err := os.ReadFile("testdata/packaging.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Documents []struct {
			Project  string
			Document json.RawMessage
			Releases []release.Release
		}
	}
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	for _, d := range recorded.Documents {
		got, _, err := DecodeIndex(d.Project, d.Document)
		if err != nil {
			t.Errorf("%s: %v", d.Project, err)
			continue
		}
		want := map[string]release.Release{}
		for _, r := range d.Releases {
			want[r.Version] = r
		}
		for _, r := range got {
			if unlikePackaging[d.Project+" "+r.Version] {
				continue
			}
			w, ok := want[r.Version]
			delete(want, r.Version)
			if !ok || !r.Published.Equal(w.Published) || r.Yanked != w.Yanked || r.Prerelease != w.Prerelease {
				t.Errorf("%s: read %+v; packaging read %+v", d.Project, r, w)
			}
		}
		for v := range want {
			t.Errorf("%s: %s was passed over", d.Project, v)
		}
	}
}
