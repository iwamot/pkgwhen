package npm

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/iwamot/pkgwhen/internal/release"
)

// TestDecodeAgreesWithSemver holds what is read from real packages to what
// their documents say, a version being a pre-release when semver, the package
// npm reads versions with, takes it for one. Each document keeps a few
// versions of every kind the package has.
func TestDecodeAgreesWithSemver(t *testing.T) {
	data, err := os.ReadFile("testdata/semver.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Documents []struct {
			Package  string
			Document json.RawMessage
			Releases []release.Release
		}
	}
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	for _, d := range recorded.Documents {
		got, _, err := Decode(d.Document)
		if err != nil {
			t.Errorf("%s: %v", d.Package, err)
			continue
		}
		want := map[string]release.Release{}
		for _, r := range d.Releases {
			want[r.Version] = r
		}
		for _, r := range got {
			w, ok := want[r.Version]
			delete(want, r.Version)
			if !ok || !r.Published.Equal(w.Published) || r.Deprecated != w.Deprecated || r.Prerelease != w.Prerelease {
				t.Errorf("%s: read %+v; the document says %+v", d.Package, r, w)
			}
		}
		for v := range want {
			t.Errorf("%s: %s was passed over", d.Package, v)
		}
	}
}
