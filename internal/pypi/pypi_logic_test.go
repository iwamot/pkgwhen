package pypi

import (
	"reflect"
	"slices"
	"testing"
	"time"

	pep440 "github.com/aquasecurity/go-pep440-version"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

// PEP 592 gives false, true, or the reason, which may be empty or read like
// false.
func TestReadYanked(t *testing.T) {
	for _, tt := range []struct {
		data []byte
		want bool
	}{
		{[]byte(`false`), false},
		{[]byte(`true`), true},
		{[]byte(`"broken build"`), true},
		{[]byte(`"false"`), true},
		{[]byte(`""`), true},
		{[]byte(`null`), false},
	} {
		if got, err := readYanked(tt.data); err != nil || got != tt.want {
			t.Errorf("readYanked(%s) = %v, %v; want %v", tt.data, got, err, tt.want)
		}
	}
}

func TestReadYankedRefuses(t *testing.T) {
	for _, tt := range []struct {
		data []byte
		want string
	}{
		{[]byte(`1`), "json: cannot unmarshal number into Go value of type string"},
		{[]byte(`{}`), "json: cannot unmarshal object into Go value of type string"},
		{nil, "unexpected end of JSON input"},
	} {
		if got, err := readYanked(tt.data); got || err == nil || err.Error() != tt.want {
			t.Errorf("readYanked(%s) = %v, %v; want %q", tt.data, got, err, tt.want)
		}
	}
}

func TestNormalizeName(t *testing.T) {
	for _, tt := range []struct{ name, want string }{
		// The examples of the specification.
		{"friendly-bard", "friendly-bard"},
		{"Friendly-Bard", "friendly-bard"},
		{"FRIENDLY-BARD", "friendly-bard"},
		{"friendly.bard", "friendly-bard"},
		{"friendly_bard", "friendly-bard"},
		{"friendly--bard", "friendly-bard"},
		{"FrIeNdLy-._.-bArD", "friendly-bard"},
		{"zope.interface.x2", "zope-interface-x2"},
		{"_", "-"},
		{"", ""},
	} {
		if got := normalizeName(tt.name); got != tt.want {
			t.Errorf("normalizeName(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestIndexURL(t *testing.T) {
	for _, tt := range []struct{ name, want string }{
		{"requests", "https://pypi.org/simple/requests/"},
		{"PyYAML", "https://pypi.org/simple/pyyaml/"},
		{"zope._-interface", "https://pypi.org/simple/zope-interface/"},
		// What PyPI does not allow is asked for whole.
		{"requests#x", "https://pypi.org/simple/requests%23x/"},
		{"requests?x=1", "https://pypi.org/simple/requests%3Fx=1/"},
		{"requests/x", "https://pypi.org/simple/requests%2Fx/"},
		{"requests%20", "https://pypi.org/simple/requests%2520/"},
		{"%zz", "https://pypi.org/simple/%25zz/"},
		{"é ", "https://pypi.org/simple/%C3%A9%20/"},
		{"..", "https://pypi.org/simple/-/"},
	} {
		if got := IndexURL(tt.name); got != tt.want {
			t.Errorf("IndexURL(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The extensions are the ones of uv, which reads the .tar before a
// compression in any case, and nothing else.
func TestSdistStem(t *testing.T) {
	for _, tt := range []struct {
		filename, stem string
		ok             bool
	}{
		{"pkg-1.0.tar.gz", "pkg-1.0", true},
		{"pkg-1.0.tar.bz2", "pkg-1.0", true},
		{"pkg-1.0.tar.xz", "pkg-1.0", true},
		{"pkg-1.0.tar.lz", "pkg-1.0", true},
		{"pkg-1.0.tar.lzma", "pkg-1.0", true},
		{"pkg-1.0.tar.zst", "pkg-1.0", true},
		{"pkg-1.0.zip", "pkg-1.0", true},
		{"pkg-1.0.tar", "pkg-1.0", true},
		{"pkg-1.0.tgz", "pkg-1.0", true},
		{"pkg-1.0.tbz", "pkg-1.0", true},
		{"pkg-1.0.txz", "pkg-1.0", true},
		{"pkg-1.0.tlz", "pkg-1.0", true},
		{"pkg-1.0.TAR.gz", "pkg-1.0", true},
		{"pkg-1.0.Tar.xz", "pkg-1.0", true},
		// Only the last extension goes.
		{"pkg-1.0.tar.tar.gz", "pkg-1.0.tar", true},
		{"pkg-1.0.zip.zip", "pkg-1.0.zip", true},
		{".tar.gz", "", true},
		{"pkg-1.0.gz", "", false},
		{"pkg-1.0tar.gz", "", false},
		{"tar.gz", "", false},
		{"pkg-1.0.tar.GZ", "", false},
		{"pkg-1.0.ZIP", "", false},
		{"pkg-1.0.TAR", "", false},
		{"pkg-1.0-py2.7.egg", "", false},
		{"pkg-1.0-py3-none-any.whl", "", false},
		{"pkg-1.0", "", false},
		{"", "", false},
	} {
		if got, ok := sdistStem(tt.filename); got != tt.stem || ok != tt.ok {
			t.Errorf("sdistStem(%q) = %q, %v; want %q, %v", tt.filename, got, ok, tt.stem, tt.ok)
		}
	}
}

// The files are ones that PyPI has.
func TestFileVersion(t *testing.T) {
	for _, tt := range []struct {
		filename, name, version string
		ok                      bool
	}{
		{"numpy-1.6.0.zip", "numpy", "1.6.0", true},
		{"pytz-2005k.tar.bz2", "pytz", "2005k", true},
		{"PyYAML-3.10.tar.gz", "pyyaml", "3.10", true},
		{"zope_interface-8.0.tar.gz", "zope.interface", "8.0", true},
		{"python-dateutil-1.4.tar.gz", "Python_DateUtil", "1.4", true},
		{"docutils-0.15.1-post1.tar.gz", "docutils", "0.15.1-post1", true},
		{"torch-1.0.0-cp27-cp27m-manylinux1_x86_64.whl", "torch", "1.0.0", true},
		{"numpy-1.13.3-2-cp27-none-win32.whl", "numpy", "1.13.3", true},
		// Formats that uv does not read.
		{"setuptools-0.6b1-py2.3.egg", "setuptools", "", false},
		{"setuptools-0.6c4-1.src.rpm", "setuptools", "", false},
		{"Genshi-0.6.win32.exe", "genshi", "", false},
		{"Twisted-10.1.0.winxp32-py2.5.msi", "twisted", "", false},
		{"torch-1.0.0-cp27-cp27m-manylinux1_x86_64.WHL", "torch", "", false},
		// Of another project.
		{"torch-1.0.0-cp27-cp27m-manylinux1_x86_64.whl", "torchvision", "", false},
		{"python-dateutil-1.4.tar.gz", "dateutil", "", false},
		// The name alone does not tell, but no version of PEP 440 is left.
		{"python-dateutil-1.4.tar.gz", "python", "dateutil-1.4", true},
		{"", "", "", false},
	} {
		if got, ok := fileVersion(tt.filename, tt.name); got != tt.version || ok != tt.ok {
			t.Errorf("fileVersion(%q, %q) = %q, %v; want %q, %v", tt.filename, tt.name, got, ok, tt.version, tt.ok)
		}
	}
}

func TestWheelVersion(t *testing.T) {
	for _, tt := range []struct {
		stem, normalized, version string
		ok                        bool
	}{
		{"requests-2.32.0-py3-none-any", "requests", "2.32.0", true},
		// With a build tag, and with a variant as well.
		{"requests-2.32.0-1-py3-none-any", "requests", "2.32.0", true},
		{"requests-2.32.0-1-py3-none-any-x86_64_v3", "requests", "2.32.0", true},
		{"requests-2.32.0-py3-none", "requests", "", false},
		{"requests-2.32.0-1-py3-none-any-v3-extra", "requests", "", false},
		{"Zope.Interface-8.0-py3-none-any", "zope-interface", "8.0", true},
		{"zope_interface-8.0-py3-none-any", "zope-interface", "8.0", true},
		{"zope__interface-8.0-py3-none-any", "zope-interface", "8.0", true},
		// A dash in the name ends it.
		{"zope-interface-8.0-py3-none-any", "zope-interface", "", false},
		{"zopeinterface-8.0-py3-none-any", "zope-interface", "", false},
		{"", "requests", "", false},
	} {
		if got, ok := wheelVersion(tt.stem, tt.normalized); got != tt.version || ok != tt.ok {
			t.Errorf("wheelVersion(%q, %q) = %q, %v; want %q, %v", tt.stem, tt.normalized, got, ok, tt.version, tt.ok)
		}
	}
}

func TestSdistVersion(t *testing.T) {
	for _, tt := range []struct {
		stem, normalized, version string
		ok                        bool
	}{
		{"requests-2.32.0", "requests", "2.32.0", true},
		{"Requests-2", "requests", "2", true},
		{"zope.interface-6.0", "zope-interface", "6.0", true},
		{"zope-interface-6.0", "zope-interface", "6.0", true},
		{"mercurial-3.3-rc", "mercurial", "3.3-rc", true},
		{"foo-1-2-3", "foo", "1-2-3", true},
		// No version.
		{"requests", "requests", "", false},
		{"requests-", "requests", "", false},
		// Another name, longer, shorter, or as long.
		{"requests2-1.0", "requests", "", false},
		{"request-1.0", "requests", "", false},
		{"requestz-1.0", "requests", "", false},
		{"", "requests", "", false},
		{"-1", "", "1", true},
	} {
		if got, ok := sdistVersion(tt.stem, tt.normalized); got != tt.version || ok != tt.ok {
			t.Errorf("sdistVersion(%q, %q) = %q, %v; want %q, %v", tt.stem, tt.normalized, got, ok, tt.version, tt.ok)
		}
	}
}

func TestSameName(t *testing.T) {
	for _, tt := range []struct {
		written, normalized string
		want                bool
	}{
		{"zope-interface", "zope-interface", true},
		{"zope_interface", "zope-interface", true},
		{"zope.interface", "zope-interface", true},
		{"ZOPE_InterfaceZ2", "zope-interfacez2", true},
		{"", "", true},
		// Byte for byte, so a run of separators is not one.
		{"zope__interface", "zope-interface", false},
		{"zope", "zope-interface", false},
		{"zope-interface", "zope", false},
		{"zopeainterface", "zope-interface", false},
		{"a@", "a-", false},
		// The bytes next to the letters are left as they are.
		{"@", "`", false},
		{"[", "{", false},
		{"É", "é", false},
	} {
		if got := sameName(tt.written, tt.normalized); got != tt.want {
			t.Errorf("sameName(%q, %q) = %v, want %v", tt.written, tt.normalized, got, tt.want)
		}
	}
}

// The order is the one PEP 440 gives.
func TestCompareVersions(t *testing.T) {
	for _, tt := range []struct {
		a, b pep440.Version
		want int
	}{
		{pep440.MustParse("1.dev0"), pep440.MustParse("1.0.dev456"), -1},
		{pep440.MustParse("1.0.dev456"), pep440.MustParse("1.0a1"), -1},
		{pep440.MustParse("1.0a1"), pep440.MustParse("1.0a2.dev456"), -1},
		{pep440.MustParse("1.0a2.dev456"), pep440.MustParse("1.0a12.dev456"), -1},
		{pep440.MustParse("1.0a12"), pep440.MustParse("1.0b1.dev456"), -1},
		{pep440.MustParse("1.0b2.post345.dev456"), pep440.MustParse("1.0b2.post345"), -1},
		{pep440.MustParse("1.0b2.post345"), pep440.MustParse("1.0rc1.dev456"), -1},
		{pep440.MustParse("1.0rc1"), pep440.MustParse("1.0"), -1},
		{pep440.MustParse("1.0"), pep440.MustParse("1.0+abc.5"), -1},
		{pep440.MustParse("1.0+abc.7"), pep440.MustParse("1.0+5"), -1},
		{pep440.MustParse("1.0+5"), pep440.MustParse("1.0.post456.dev34"), -1},
		{pep440.MustParse("1.0.post456"), pep440.MustParse("1.0.15"), -1},
		{pep440.MustParse("1.10"), pep440.MustParse("1.9"), 1},
		{pep440.MustParse("1!0.1"), pep440.MustParse("2026.1"), 1},
		// Spellings of one version.
		{pep440.MustParse("1"), pep440.MustParse("1.0.0"), 0},
		{pep440.MustParse("v1.0"), pep440.MustParse(" 1.0"), 0},
		{pep440.MustParse("1.1-ALPHA-1"), pep440.MustParse("1.1a1"), 0},
		{pep440.MustParse("1.1c"), pep440.MustParse("1.1rc0"), 0},
		{pep440.MustParse("1.0-1"), pep440.MustParse("1.0.post1"), 0},
		{pep440.MustParse("1.0-r4"), pep440.MustParse("1.0.post4"), 0},
		// No version comes before any.
		{pep440.Version{}, pep440.MustParse("0.dev0"), -1},
		{pep440.MustParse("0.dev0"), pep440.Version{}, 1},
		{pep440.Version{}, pep440.Version{}, 0},
	} {
		if got := compareVersions(tt.a, tt.b); got != tt.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

var threeVersions = versionTable{
	{pep440.MustParse("1.0a1"), "1.0a1"},
	{pep440.MustParse("1.0"), "1.0"},
	{pep440.MustParse("1.10"), "1.10"},
}

func TestFindOfVersionTable(t *testing.T) {
	for _, tt := range []struct {
		table   versionTable
		version pep440.Version
		at      int
		ok      bool
	}{
		{threeVersions, pep440.MustParse("1.0-ALPHA-1"), 0, true},
		{threeVersions, pep440.MustParse("1.0.0"), 1, true},
		{threeVersions, pep440.MustParse("1.10"), 2, true},
		{threeVersions, pep440.MustParse("0.9"), 0, false},
		{threeVersions, pep440.MustParse("1.1"), 2, false},
		{threeVersions, pep440.MustParse("2"), 3, false},
		{threeVersions, pep440.Version{}, 0, false},
		{nil, pep440.MustParse("1.0"), 0, false},
	} {
		if at, ok := tt.table.find(tt.version); at != tt.at || ok != tt.ok {
			t.Errorf("%v.find(%q) = %d, %v; want %d, %v", tt.table, tt.version, at, ok, tt.at, tt.ok)
		}
	}
}

func TestNewVersionTable(t *testing.T) {
	for _, tt := range []struct {
		labels []string
		want   versionTable
	}{
		{nil, nil},
		{[]string{"1.10", "1.0a1", "1.0"}, threeVersions},
		// The first spelling of each stays, and what is not PEP 440 goes.
		{[]string{"1.0", "2004d", "1.0.0", "1.0a1", "", "1.10", "1.0-ALPHA-1", "1"}, threeVersions},
		{[]string{"1.0.0", "1.0"}, versionTable{{pep440.MustParse("1.0.0"), "1.0.0"}}},
		{[]string{"latest"}, nil},
	} {
		if got := newVersionTable(tt.labels); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("newVersionTable(%q) = %v, want %v", tt.labels, got, tt.want)
		}
	}
}

var (
	now       = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC) // 1788868800
	april10   = time.Date(2024, 4, 10, 10, 0, 5, 0, time.UTC)
	april11   = time.Date(2024, 4, 11, 0, 0, 0, 0, time.UTC)
	justAfter = time.Date(2024, 4, 10, 10, 0, 5, 1000, time.UTC)
)

// The status alone says whether there is a project. Only the body of a 200 is
// read.
func TestReadIndex(t *testing.T) {
	for _, tt := range []struct {
		name     string
		resp     fetch.Response
		now      time.Time
		want     []release.Release
		archived bool
		found    bool
	}{
		{
			"pkg", fetch.Response{Status: 200, Body: []byte(`{"files": [{"filename": "pkg-1.0.tar.gz", "upload-time": "2024-04-10T10:00:05Z"}], "project-status": {"status": "archived"}}`)}, now,
			[]release.Release{{Version: "1.0", Published: april10}}, true, true,
		},
		{"pkg", fetch.Response{Status: 200, Body: []byte(`{"files": [], "versions": []}`)}, now, nil, false, true},
		{"pkg", fetch.Response{Status: 404, Body: []byte(`<html>`)}, now, nil, false, false},
		{"pkg", fetch.Response{Status: 404, Body: []byte(`{"files": [{"filename": "pkg-1.0.tar.gz", "upload-time": "2024-04-10T10:00:05Z"}], "project-status": {"status": "archived"}}`)}, now, nil, false, false},
	} {
		if got, archived, found, err := readIndex(tt.name, tt.resp, tt.now); err != nil || archived != tt.archived || found != tt.found || !slices.Equal(got, tt.want) {
			t.Errorf("readIndex(%q, %d %s) = %v, %v, %v, %v; want %v, %v, %v", tt.name, tt.resp.Status, tt.resp.Body, got, archived, found, err, tt.want, tt.archived, tt.found)
		}
	}
}

func TestReadIndexRefuses(t *testing.T) {
	for _, tt := range []struct {
		name string
		resp fetch.Response
		now  time.Time
		want string
	}{
		{"pkg", fetch.Response{Status: 200, Body: []byte(`<html>`)}, now, "HTTP 200 without the registry's document: invalid character '<' looking for beginning of value; check the network, then retry"},
		{"pkg", fetch.Response{Status: 429, RateLimitRemaining: "0", RateLimitReset: "1788869520"}, now, "rate limited for 12m"},
		{"pkg", fetch.Response{Status: 503}, now, "HTTP 503; the registry is failing, retry later"},
		{"pkg", fetch.Response{Status: 406}, now, "unexpected HTTP 406; retry once, and if it persists the registry is rejecting the request"},
	} {
		if got, archived, _, err := readIndex(tt.name, tt.resp, tt.now); got != nil || archived || err == nil || err.Error() != tt.want {
			t.Errorf("readIndex(%q, %+v) = %v, %v, %v; want %q", tt.name, tt.resp, got, archived, err, tt.want)
		}
	}
}

func TestDecodeIndex(t *testing.T) {
	for _, tt := range []struct {
		name     string
		data     []byte
		want     []release.Release
		archived bool
	}{
		// Listed in another order and spelling than the files, with a version
		// that has no file, one that is not PEP 440, and files uv does not
		// read. What those say of themselves is not looked at.
		{
			"Pkg",
			[]byte(`{
				"meta": {"api-version": "1.4"},
				"name": "pkg",
				"versions": ["69.3.0", "0.15", "2004d", "3.0", "1.1a1"],
				"files": [
					{"filename": "pkg-69.3.tar.gz", "upload-time": "2024-04-10T10:00:05.000001Z", "yanked": false},
					{"filename": "pkg-69.3-py3-none-any.whl", "upload-time": "2024-04-10T10:00:05.000000Z", "yanked": "broken build"},
					{"filename": "pkg-1.1.alpha.1.tar.gz", "upload-time": "2024-04-11T00:00:00Z", "yanked": false},
					{"filename": "pkg-0.15.1-post1.tar.gz", "upload-time": "2024-04-11T00:00:00Z"},
					{"filename": "pkg-0.15.zip", "upload-time": "2024-04-10T10:00:05Z", "yanked": false},
					{"filename": "pkg-2004d.tar.gz", "upload-time": "yesterday", "yanked": false},
					{"filename": "pkg-3.0-py2.7.egg", "upload-time": "yesterday", "yanked": false}
				]
			}`),
			[]release.Release{
				{Version: "0.15", Published: april10},
				{Version: "0.15.1.post1", Published: april11},
				{Version: "1.1a1", Published: april11, Prerelease: true},
				{Version: "69.3.0", Published: april10, Yanked: true},
			},
			false,
		},
		// PEP 792 has four statuses.
		{"pkg", []byte(`{"files": [], "project-status": {"status": "archived", "reason": "x"}}`), nil, true},
		{"pkg", []byte(`{"files": [], "project-status": {"status": "active"}}`), nil, false},
		{"pkg", []byte(`{"files": [], "project-status": {"status": "deprecated"}}`), nil, false},
		{"pkg", []byte(`{"files": [], "project-status": {"status": "quarantined"}}`), nil, false},
		{"pkg", []byte(`{}`), nil, false},
	} {
		if got, archived, err := DecodeIndex(tt.name, tt.data); err != nil || archived != tt.archived || !slices.Equal(got, tt.want) {
			t.Errorf("DecodeIndex(%q, %s) = %v, %v, %v; want %v, %v", tt.name, tt.data, got, archived, err, tt.want, tt.archived)
		}
	}
}

func TestDecodeIndexRefuses(t *testing.T) {
	for _, tt := range []struct {
		name string
		data []byte
		want string
	}{
		{"pkg", nil, "HTTP 200 without the registry's document: unexpected end of JSON input; check the network, then retry"},
		{"pkg", []byte(`<!DOCTYPE html>`), "HTTP 200 without the registry's document: invalid character '<' looking for beginning of value; check the network, then retry"},
		{"pkg", []byte(`[]`), "HTTP 200 without the registry's document: json: cannot unmarshal array into Go value of type pypi.index; check the network, then retry"},
		{
			"pkg", []byte(`{"files": [{"filename": "pkg-1.0.tar.gz", "upload-time": "2024-04-10T10:00:05Z"}, {"filename": "pkg-2.0.tar.gz", "upload-time": null}], "project-status": {"status": "archived"}}`),
			`pkg-2.0.tar.gz: parsing time "" as "2006-01-02T15:04:05.999999999Z07:00": cannot parse "" as "2006"`,
		},
	} {
		if got, archived, err := DecodeIndex(tt.name, tt.data); got != nil || archived || err == nil || err.Error() != tt.want {
			t.Errorf("DecodeIndex(%q, %s) = %v, %v, %v; want %q", tt.name, tt.data, got, archived, err, tt.want)
		}
	}
}

func TestUploads(t *testing.T) {
	for _, tt := range []struct {
		name  string
		files []file
		want  []upload
	}{
		{"pkg", nil, nil},
		{
			"pkg",
			[]file{
				{Filename: "pkg-2.0.tar.gz", UploadTime: "2024-04-11T00:00:00Z", Yanked: true},
				{Filename: "pkg-1.0-py2.7.egg", UploadTime: "2024-04-10T10:00:05Z"},
				{Filename: "pkg-1.0.tar.gz", UploadTime: "2024-04-10T10:00:05Z"},
			},
			[]upload{{pep440.MustParse("2.0"), april11, true}, {pep440.MustParse("1.0"), april10, false}},
		},
	} {
		if got, err := uploads(tt.name, tt.files); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("uploads(%q, %v) = %v, %v; want %v", tt.name, tt.files, got, err, tt.want)
		}
	}
}

// The first file that cannot be read is the one named.
func TestUploadsRefuses(t *testing.T) {
	for _, tt := range []struct {
		name  string
		files []file
		want  string
	}{
		{
			"pkg",
			[]file{
				{Filename: "pkg-1.0.tar.gz", UploadTime: "2024-04-10T10:00:05Z"},
				{Filename: "pkg-3.0.tar.gz", UploadTime: "yesterday"},
				{Filename: "pkg-2.0.tar.gz", UploadTime: "tomorrow"},
			},
			`pkg-3.0.tar.gz: parsing time "yesterday" as "2006-01-02T15:04:05.999999999Z07:00": cannot parse "yesterday" as "2006"`,
		},
	} {
		if got, err := uploads(tt.name, tt.files); got != nil || err == nil || err.Error() != tt.want {
			t.Errorf("uploads(%q, %v) = %v, %v; want %q", tt.name, tt.files, got, err, tt.want)
		}
	}
}

func TestReadFile(t *testing.T) {
	for _, tt := range []struct {
		name   string
		file   file
		want   upload
		counts bool
	}{
		{"pkg", file{Filename: "pkg-1.0.tar.gz", UploadTime: "2024-04-10T10:00:05.000001Z"}, upload{pep440.MustParse("1.0"), justAfter, false}, true},
		{"pkg", file{Filename: "pkg-1.0-py3-none-any.whl", UploadTime: "2024-04-10T19:00:05+09:00", Yanked: true}, upload{pep440.MustParse("1.0"), april10, true}, true},
		{"mercurial", file{Filename: "mercurial-3.3-rc.tar.gz", UploadTime: "2024-04-11T00:00:00Z"}, upload{pep440.MustParse("3.3-rc"), april11, false}, true},
		// Not a file uv reads, or not a version of PEP 440.
		{"pkg", file{Filename: "pkg-1.0-py2.7.egg", UploadTime: "yesterday", Yanked: true}, upload{}, false},
		{"sympy", file{Filename: "sympy-0.7.2-py3.3.tar.gz", UploadTime: "yesterday"}, upload{}, false},
		{"collective.recipe.template", file{Filename: "collective.recipe.template-1.4dev-r93307.tar.gz"}, upload{}, false},
		{"pkg", file{}, upload{}, false},
	} {
		if got, counts, err := readFile(tt.name, tt.file); err != nil || counts != tt.counts || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("readFile(%q, %+v) = %v, %v, %v; want %v, %v", tt.name, tt.file, got, counts, err, tt.want, tt.counts)
		}
	}
}

func TestReadFileRefuses(t *testing.T) {
	for _, tt := range []struct {
		name string
		file file
		want string
	}{
		{"pkg", file{Filename: "pkg-1.0.tar.gz"}, `pkg-1.0.tar.gz: parsing time "" as "2006-01-02T15:04:05.999999999Z07:00": cannot parse "" as "2006"`},
		{"pkg", file{Filename: "pkg-1.0.tar.gz", UploadTime: "2024-04-10"}, `pkg-1.0.tar.gz: parsing time "2024-04-10" as "2006-01-02T15:04:05.999999999Z07:00": cannot parse "" as "T"`},
	} {
		if got, counts, err := readFile(tt.name, tt.file); !reflect.DeepEqual(got, upload{}) || counts || err == nil || err.Error() != tt.want {
			t.Errorf("readFile(%q, %+v) = %v, %v, %v; want %q", tt.name, tt.file, got, counts, err, tt.want)
		}
	}
}

func TestLabels(t *testing.T) {
	for _, tt := range []struct {
		listed  []string
		uploads []upload
		want    []string
	}{
		{nil, nil, nil},
		{[]string{"1.0.0", "2004d"}, nil, []string{"1.0.0", "2004d"}},
		{[]string{"2", "1.0.0"}, []upload{{version: pep440.MustParse("1.0")}, {version: pep440.MustParse("3.3-RC")}}, []string{"2", "1.0.0", "1.0", "3.3rc0"}},
		{nil, []upload{{version: pep440.MustParse("v1-1")}, {version: pep440.MustParse("1.0")}}, []string{"1.post1", "1.0"}},
	} {
		if got := labels(tt.listed, tt.uploads); !slices.Equal(got, tt.want) {
			t.Errorf("labels(%q, %v) = %q, want %q", tt.listed, tt.uploads, got, tt.want)
		}
	}
}

func TestReleases(t *testing.T) {
	for _, tt := range []struct {
		table   versionTable
		uploads []upload
		want    []release.Release
	}{
		{nil, nil, nil},
		{threeVersions, nil, nil},
		// In the order of the table, without the version that has none.
		{
			threeVersions,
			[]upload{{pep440.MustParse("1.10"), april10, false}, {pep440.MustParse("1.0a1"), april11, false}, {pep440.MustParse("1.10.0"), april11, true}},
			[]release.Release{{Version: "1.0a1", Published: april11, Prerelease: true}, {Version: "1.10", Published: april10, Yanked: true}},
		},
		// A version that is not in the table has no label to go under.
		{threeVersions, []upload{{pep440.MustParse("9"), april10, false}, {pep440.MustParse("1"), april10, false}, {published: april10}}, []release.Release{{Version: "1.0", Published: april10}}},
	} {
		if got := releases(tt.table, tt.uploads); !slices.Equal(got, tt.want) {
			t.Errorf("releases(%v, %v) = %v, want %v", tt.table, tt.uploads, got, tt.want)
		}
	}
}

func TestReleaseOf(t *testing.T) {
	for _, tt := range []struct {
		version parsed
		uploads []upload
		want    release.Release
	}{
		{parsed{pep440.MustParse("1.0"), "1.0.0"}, []upload{{published: april10}}, release.Release{Version: "1.0.0", Published: april10}},
		// The earliest upload, wherever it is, and one that is yanked is enough.
		{parsed{pep440.MustParse("1.0"), "1.0"}, []upload{{published: justAfter, yanked: true}, {published: april10}, {published: april11}}, release.Release{Version: "1.0", Published: april10, Yanked: true}},
		{parsed{pep440.MustParse("1.0"), "1.0"}, []upload{{published: april10}, {published: april11, yanked: true}}, release.Release{Version: "1.0", Published: april10, Yanked: true}},
		// PEP 440 counts a development release as a pre-release, and a
		// post-release not.
		{parsed{pep440.MustParse("1.0rc1"), "1.0rc1"}, []upload{{published: april10}}, release.Release{Version: "1.0rc1", Published: april10, Prerelease: true}},
		{parsed{pep440.MustParse("1.0.dev3"), "1.0.dev3"}, []upload{{published: april10}}, release.Release{Version: "1.0.dev3", Published: april10, Prerelease: true}},
		{parsed{pep440.MustParse("1.0.post1"), "1.0.post1"}, []upload{{published: april10}}, release.Release{Version: "1.0.post1", Published: april10}},
		{parsed{}, nil, release.Release{}},
	} {
		if got := releaseOf(tt.version, tt.uploads); got != tt.want {
			t.Errorf("releaseOf(%v, %v) = %v, want %v", tt.version, tt.uploads, got, tt.want)
		}
	}
}

var listed = []release.Release{{Version: "2004d"}, {Version: "2.32.0", Published: april10}, {Version: "1.0-RC-1"}, {Version: "1.0"}, {Version: "1.0.0", Published: april11}}

func TestFind(t *testing.T) {
	for _, tt := range []struct {
		releases []release.Release
		version  string
		want     release.Release
		ok       bool
	}{
		{listed, "2.32", release.Release{Version: "2.32.0", Published: april10}, true},
		{listed, "2.32.0", release.Release{Version: "2.32.0", Published: april10}, true},
		{listed, "v2.32.0.0", release.Release{Version: "2.32.0", Published: april10}, true},
		{listed, "1.0c1", release.Release{Version: "1.0-RC-1"}, true},
		{listed, "1.0.0", release.Release{Version: "1.0"}, true},
		{listed, "2.32.1", release.Release{}, false},
		{listed, "1.0.post1", release.Release{}, false},
		// Not PEP 440, though one is spelled the same.
		{listed, "2004d", release.Release{}, false},
		{listed, "latest", release.Release{}, false},
		{listed, "", release.Release{}, false},
		{nil, "1.0", release.Release{}, false},
	} {
		if got, ok := Find(tt.releases, tt.version); got != tt.want || ok != tt.ok {
			t.Errorf("Find(%v, %q) = %v, %v; want %v, %v", tt.releases, tt.version, got, ok, tt.want, tt.ok)
		}
	}
}
