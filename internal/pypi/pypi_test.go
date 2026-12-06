package pypi

import (
	"strings"
	"testing"
	"time"

	"github.com/iwamot/pkgwhen/internal/release"
)

func TestIndexURL(t *testing.T) {
	if got := IndexURL("My._-Project"); got != "https://pypi.org/simple/my-project/" {
		t.Errorf("IndexURL = %q", got)
	}
}

func TestDecodeIndexArchived(t *testing.T) {
	tests := []struct {
		name string
		body string
		want bool
	}{
		{"archived", `{"project-status":{"status":"archived"}}`, true},
		{"active", `{"project-status":{"status":"active"}}`, false},
		{"quarantined", `{"project-status":{"status":"quarantined"}}`, false},
		{"missing status", `{"name":"example"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, got, err := DecodeIndex("example", []byte(tt.body))
			if err != nil || got != tt.want {
				t.Errorf("archived = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestFileVersion(t *testing.T) {
	tests := []struct {
		project, filename string
		want              string // "" when uv does not count the file
	}{
		{"requests", "requests-2.32.0-py3-none-any.whl", "2.32.0"},
		{"requests", "requests-2.32.0-1-py3-none-any.whl", "2.32.0"},
		{"requests", "requests-2.32.0-1-py3-none-any-x86_64_v3.whl", "2.32.0"},
		{"pyyaml", "PyYAML-6.0-cp311-cp311-win_amd64.whl", "6.0"},
		{"zope-interface", "zope.interface-7.0-cp312-cp312-win_amd64.whl", "7.0"},
		{"requests", "requests-2.32.0-py3-none.whl", ""},
		{"requests", "requests-2.32.0-1-py3-none-any-v3-extra.whl", ""},
		{"requests", "urllib3-2.0-py3-none-any.whl", ""},
		{"requests", "requests-2.32.0.tar.gz", "2.32.0"},
		{"requests", "requests-2.32.0.TAR.gz", "2.32.0"},
		{"requests", "requests-2.32.0.tar.bz2", "2.32.0"},
		{"requests", "requests-2.32.0.tar.xz", "2.32.0"},
		{"requests", "requests-2.32.0.tar.lz", "2.32.0"},
		{"requests", "requests-2.32.0.tar.lzma", "2.32.0"},
		{"requests", "requests-2.32.0.tar.zst", "2.32.0"},
		{"requests", "requests-2.32.0.zip", "2.32.0"},
		{"requests", "requests-2.32.0.tar", "2.32.0"},
		{"requests", "requests-2.32.0.tgz", "2.32.0"},
		{"requests", "requests-2.32.0.tbz", "2.32.0"},
		{"requests", "requests-2.32.0.txz", "2.32.0"},
		{"requests", "requests-2.32.0.tlz", "2.32.0"},
		{"pyyaml", "PyYAML-3.10.tar.gz", "3.10"},
		{"docutils", "docutils-0.15.1-post1.tar.gz", "0.15.1-post1"},
		{"requests", "requests-2.32.0.gz", ""},
		{"requests", "requests-2.32.0.ZIP", ""},
		{"requests", "requests-2.32.0-py2.7.egg", ""},
		{"numpy", "numpy-1.3.0.win32-py2.5.exe", ""},
		{"requests", "requests.tar.gz", ""},
		{"requests", "requests-.tar.gz", ""},
		{"requests", "requestz-2.32.0.tar.gz", ""},
		{"foo", "foobar-1.0.tar.gz", ""},
	}
	for _, tt := range tests {
		got, ok := fileVersion(tt.filename, tt.project)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("fileVersion(%q, %q) = %q, %v; want %q", tt.filename, tt.project, got, ok, tt.want)
		}
	}
}

func TestDecodeIndex(t *testing.T) {
	data := []byte(`{
		"versions": ["0.15", "69.3", "1.0", "1.1a1", "2004d", "3.0"],
		"files": [
			{"filename": "pkg-69.3.tar.gz", "upload-time": "2024-04-10T10:00:05.000000Z", "yanked": false},
			{"filename": "pkg-69.3.0-py3-none-any.whl", "upload-time": "2024-04-10T10:00:00.123456Z", "yanked": false},
			{"filename": "pkg-0.15-py3-none-any.whl", "upload-time": "2019-01-01T00:00:00Z", "yanked": false},
			{"filename": "pkg-0.15.post1-py3-none-any.whl", "upload-time": "2019-02-01T00:00:00Z", "yanked": false},
			{"filename": "pkg-0.15.1-post1.tar.gz", "upload-time": "2019-03-01T00:00:00Z", "yanked": false},
			{"filename": "pkg-1.0.tar.gz", "upload-time": "2020-01-01T00:00:01Z", "yanked": "broken build"},
			{"filename": "pkg-1.0-py3-none-any.whl", "upload-time": "2020-01-01T00:00:00Z", "yanked": false},
			{"filename": "pkg-1.1a1.tar.gz", "upload-time": "2020-02-01T00:00:00Z", "yanked": true},
			{"filename": "pkg-2004d.tar.gz", "upload-time": "2004-01-01T00:00:00Z"},
			{"filename": "pkg-3.0-py2.7.egg", "upload-time": "2021-01-01T00:00:00Z"}
		]
	}`)
	got, archived, err := DecodeIndex("pkg", data)
	if err != nil || archived {
		t.Fatal(err)
	}
	release.Sort(got)
	want := []release.Release{
		{Version: "69.3", Published: time.Date(2024, 4, 10, 10, 0, 0, 123456000, time.UTC)},
		{Version: "1.1a1", Published: time.Date(2020, 2, 1, 0, 0, 0, 0, time.UTC), Yanked: true, Prerelease: true},
		{Version: "1.0", Published: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), Yanked: true},
		{Version: "0.15.1.post1", Published: time.Date(2019, 3, 1, 0, 0, 0, 0, time.UTC)},
		{Version: "0.15.post1", Published: time.Date(2019, 2, 1, 0, 0, 0, 0, time.UTC)},
		{Version: "0.15", Published: time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
	if len(got) != len(want) {
		t.Fatalf("DecodeIndex = %+v", got)
	}
	for i := range want {
		if !got[i].Published.Equal(want[i].Published) || got[i].Version != want[i].Version || got[i].Yanked != want[i].Yanked || got[i].Prerelease != want[i].Prerelease {
			t.Errorf("release %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestDecodeIndexErrors(t *testing.T) {
	for _, body := range []string{
		`not json`,
		`{"files": [{"filename": "pkg-1.0.tar.gz", "upload-time": "2020-01-01T00:00:00Z", "yanked": 1}]}`,
	} {
		if _, _, err := DecodeIndex("pkg", []byte(body)); err == nil {
			t.Errorf("DecodeIndex(%s): no error", body)
		}
	}
	bad := []byte(`{"files": [{"filename": "pkg-1.0.tar.gz", "upload-time": "yesterday"}]}`)
	if _, _, err := DecodeIndex("pkg", bad); err == nil || !strings.Contains(err.Error(), "pkg-1.0.tar.gz") {
		t.Errorf("bad time err = %v", err)
	}
}

func TestFind(t *testing.T) {
	rs := []release.Release{{Version: "2.32"}, {Version: "1.0rc1"}, {Version: "2004d"}}
	tests := []struct {
		v, want string // want "" when nothing is found
	}{
		{"2.32", "2.32"},
		{"2.32.0", "2.32"},
		{"v2.32.0", "2.32"},
		{"1.0-RC-1", "1.0rc1"},
		{"2.32.1", ""},
		{"2004d", ""},
	}
	for _, tt := range tests {
		r, ok := Find(rs, tt.v)
		if r.Version != tt.want || ok != (tt.want != "") {
			t.Errorf("Find(%q) = %q, %v; want %q", tt.v, r.Version, ok, tt.want)
		}
	}
}
