package pypi

import (
	"reflect"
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

// The ways a file may spell a project's name, with whether uv takes it for
// the project in a wheel's name and in a source distribution's. A wheel's
// fields are split at dashes, so a dash in the name splits it.
var nameSpellings = []struct {
	project, spelling string
	wheel, sdist      bool
}{
	{"requests", "requests", true, true},
	{"requests", "Requests", true, true},
	{"requests", "REQUESTS", true, true},
	{"requests", "requestz", false, false},
	{"requests", "request", false, false},
	{"pyyaml", "PyYAML", true, true},
	{"zope-interface", "zope.interface", true, true},
	{"zope-interface", "zope_interface", true, true},
	{"zope-interface", "Zope_Interface", true, true},
	{"zope-interface", "zope-interface", false, true},
	{"zope-interface", "zopeinterface", false, false},
	{"foo", "foobar", false, false},
}

// Versions as files write them. A wheel's version holds no dash.
var (
	fileVersions  = []string{"2.32.0", "6.0", "3.10", "1.0rc1", "2004d"}
	sdistVersions = []string{"0.15.1-post1", "1-2-3"}
)

// What follows the version in a wheel's name: the build tag and the
// variant are optional, and the three tags are not.
var wheelTails = []struct {
	tail string
	ok   bool
}{
	{"-py3-none-any.whl", true},
	{"-1-py3-none-any.whl", true},
	{"-1-py3-none-any-x86_64_v3.whl", true},
	{"-cp311-cp311-win_amd64.whl", true},
	{"-py3-none.whl", false},
	{"-1-py3-none-any-v3-extra.whl", false},
}

// The extensions a source distribution may have, with whether uv reads it.
// The .tar of a compressed tarball is read in any case; the rest is not.
var sdistTails = []struct {
	tail string
	ok   bool
}{
	{".tar.gz", true}, {".tar.bz2", true}, {".tar.xz", true}, {".tar.lz", true},
	{".tar.lzma", true}, {".tar.zst", true}, {".zip", true}, {".tar", true},
	{".tgz", true}, {".tbz", true}, {".txz", true}, {".tlz", true},
	{".TAR.gz", true}, {".Tar.xz", true},
	{".gz", false}, {".ZIP", false}, {".tar.GZ", false}, {".TGZ", false},
	{"-py2.7.egg", false}, {".win32-py2.5.exe", false},
}

func TestFileVersionReadsTheVersionOfTheFilesUvCounts(t *testing.T) {
	check := func(filename, project, version string, ok bool) {
		t.Helper()
		want := ""
		if ok {
			want = version
		}
		got, gotOK := fileVersion(filename, project)
		if got != want || gotOK != ok {
			t.Errorf("fileVersion(%q, %q) = %q, %v; want %q, %v", filename, project, got, gotOK, want, ok)
		}
	}
	for _, n := range nameSpellings {
		for _, v := range fileVersions {
			for _, w := range wheelTails {
				check(n.spelling+"-"+v+w.tail, n.project, v, n.wheel && w.ok)
			}
		}
		for _, v := range append(fileVersions, sdistVersions...) {
			for _, s := range sdistTails {
				check(n.spelling+"-"+v+s.tail, n.project, v, n.sdist && s.ok)
			}
		}
		// A source distribution with no version is not one uv counts.
		for _, s := range []string{".tar.gz", "-.tar.gz", "-.zip"} {
			check(n.spelling+s, n.project, "", false)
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
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DecodeIndex = %+v, want %+v", got, want)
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
