package pypi

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	pep440 "github.com/aquasecurity/go-pep440-version"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

// Every way to write a project's name leads to one page, and names that are
// not the same project to different ones.
func TestIndexURLIsTheSameForEverySpelling(t *testing.T) {
	separators := []string{"-", "_", ".", "--", "._-"}
	for _, words := range [][]string{{"requests"}, {"my", "project"}, {"zope", "interface", "x2"}} {
		want := "https://pypi.org/simple/" + strings.Join(words, "-") + "/"
		for _, first := range separators {
			for _, second := range separators {
				name := words[0]
				for i, word := range words[1:] {
					name += []string{first, second}[i] + word
				}
				for _, spelling := range []string{name, strings.ToUpper(name), strings.ToUpper(name[:1]) + name[1:]} {
					if got := IndexURL(spelling); got != want {
						t.Errorf("IndexURL(%q) = %q, want %q", spelling, got, want)
					}
				}
			}
		}
	}
}

// A name PyPI does not allow is one path segment that reads back whole, so that
// it is not taken for a shorter one.
func TestIndexURLHoldsTheNameAsOneSegment(t *testing.T) {
	for _, name := range []string{"requests", "my-project"} {
		for _, end := range []string{"", "#x", "?x=1", "%20", "%zz", "%", " ", "/", "/x", "@", "日本語"} {
			got := IndexURL(name + end)
			rest, underIndex := strings.CutPrefix(got, "https://pypi.org/simple/")
			segment, ended := strings.CutSuffix(rest, "/")
			if back, err := url.PathUnescape(segment); !underIndex || !ended || err != nil || back != name+end || strings.ContainsAny(segment, "/?#") {
				t.Errorf("IndexURL(%q) = %q", name+end, got)
			}
		}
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

// The field is false, true, or the reason a file was yanked, which may be
// empty or read like false.
func TestYankedReadsEveryFormOfTheField(t *testing.T) {
	for _, before := range []yanked{false, true} {
		for field, want := range map[string]yanked{"false": false, "true": true, `""`: true, `"broken"`: true, `"false"`: true} {
			got := before
			if err := got.UnmarshalJSON([]byte(field)); err != nil || got != want {
				t.Errorf("yanked from %s = %v, %v; want %v", field, got, err, want)
			}
		}
		for _, field := range []string{"1", "{}", "[]", ""} {
			got := before
			if err := got.UnmarshalJSON([]byte(field)); err == nil {
				t.Errorf("yanked from %q = %v, want an error", field, got)
			}
		}
	}
}

// The stem is what comes before an extension uv reads, whatever the stem
// itself looks like.
func TestSdistStemCutsTheExtensionsUvReads(t *testing.T) {
	for _, stem := range []string{"pkg-1.0", "pkg", "pkg-1.0.tar", "a.zip", "x"} {
		for _, s := range sdistTails {
			want := ""
			if s.ok {
				want = stem
			}
			if s.tail == ".gz" && strings.HasSuffix(stem, ".tar") {
				continue // together they are a .tar.gz
			}
			if got, ok := sdistStem(stem + s.tail); got != want || ok != s.ok {
				t.Errorf("sdistStem(%q) = %q, %v; want %q, %v", stem+s.tail, got, ok, want, s.ok)
			}
		}
	}
}

// A normalized name is lower case with one dash for every run of separators,
// and is its own normal form.
func TestNormalizeNameJoinsTheWordsWithOneDash(t *testing.T) {
	for _, first := range []string{"-", "_", ".", "--", "._-"} {
		for _, second := range []string{"-", "_", ".", "--", "._-"} {
			for _, name := range []string{"my" + first + "project" + second + "x2", "My" + first + "PROJECT" + second + "X2"} {
				if got := normalizeName(name); got != "my-project-x2" {
					t.Errorf("normalizeName(%q) = %q", name, got)
				}
			}
		}
	}
	if got := normalizeName("my-project-x2"); got != "my-project-x2" {
		t.Errorf("normalizeName changed a normal form to %q", got)
	}
}

// A written name is the normalized one when they are the same length and
// every byte agrees, case aside, with any separator for a dash.
func TestSameNameComparesByteForByte(t *testing.T) {
	agrees := map[byte]string{'a': "aA", 'z': "zZ", '-': "-_.", '2': "2"}
	for _, normalized := range []string{"a-z", "z2a", "-"} {
		for _, written := range nameTexts("aAzZ-_.2@[", len(normalized)) {
			want := len(written) == len(normalized)
			for i := range min(len(written), len(normalized)) {
				want = want && strings.IndexByte(agrees[normalized[i]], written[i]) >= 0
			}
			if got := sameName(written, normalized); got != want {
				t.Errorf("sameName(%q, %q) = %v", written, normalized, got)
			}
		}
	}
}

// nameTexts are every string of up to size of the letters given.
func nameTexts(letters string, size int) []string {
	out := []string{""}
	frontier := out
	for range size {
		var next []string
		for _, s := range frontier {
			for _, c := range letters {
				next = append(next, s+string(c))
			}
		}
		out = append(out, next...)
		frontier = next
	}
	return out
}

// tableLabels are labels in PEP 440 order, those in one group being spellings
// of one version.
var tableLabels = [][]string{{"0.9"}, {"1.0a1", "1.0-ALPHA-1"}, {"1.0", "1", "1.0.0"}, {"1.0.post1", "1.0-1"}, {"1.10"}}

// Whatever labels a table is made from, in either order, it holds the first
// spelling of each version, lowest version first, without what is not
// PEP 440.
func TestNewVersionTableKeepsTheFirstSpellingOfEachVersion(t *testing.T) {
	var all []string
	for _, group := range tableLabels {
		all = append(all, group...)
	}
	for mask := range 1 << len(all) {
		labels := []string{"2004d"}
		for i, label := range all {
			if mask>>i&1 == 1 {
				labels = append(labels, label)
			}
		}
		for range 2 {
			slices.Reverse(labels)
			var want []string
			for _, group := range tableLabels {
				if i := slices.IndexFunc(labels, func(label string) bool { return slices.Contains(group, label) }); i >= 0 {
					want = append(want, labels[i])
				}
			}
			var got []string
			for _, p := range newVersionTable(labels) {
				got = append(got, p.label)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("newVersionTable(%q) = %q, want %q", labels, got, want)
			}
		}
	}
}

// Every spelling of a version is found where the version is in the table.
func TestVersionTableFindsEverySpelling(t *testing.T) {
	var table versionTable
	for _, group := range tableLabels {
		table = append(table, parsed{pep440.MustParse(group[0]), group[0]})
	}
	for i, group := range tableLabels {
		for _, spelling := range group {
			if got := table.find(pep440.MustParse(spelling)); got != i {
				t.Errorf("find(%q) = %d, want %d", spelling, got, i)
			}
		}
	}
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
		for _, v := range slices.Concat(fileVersions, sdistVersions) {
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

// published is a file of the project pkg: the version its name holds, empty
// when the file is not one uv counts, and what it adds to that version. Two
// files are of one version when they are but for trailing zeros.
type published struct {
	filename, normal string
	uploaded         string
	at               time.Time
	yankedField      string
	yanked, pre      bool
}

var publishedFiles = []published{
	{"pkg-69.3.tar.gz", "69.3", "2024-04-10T10:00:05.000000Z", time.Date(2024, 4, 10, 10, 0, 5, 0, time.UTC), `false`, false, false},
	{"pkg-69.3.0-py3-none-any.whl", "69.3.0", "2024-04-10T10:00:00.123456Z", time.Date(2024, 4, 10, 10, 0, 0, 123456000, time.UTC), `false`, false, false},
	{"pkg-69.3-py2-none-any.whl", "69.3", "2024-04-10T10:00:09Z", time.Date(2024, 4, 10, 10, 0, 9, 0, time.UTC), `"broken build"`, true, false},
	{"pkg-0.15-py3-none-any.whl", "0.15", "2019-01-01T00:00:00Z", time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC), ``, false, false},
	{"pkg-0.15.1-post1.tar.gz", "0.15.1.post1", "2019-03-01T00:00:00Z", time.Date(2019, 3, 1, 0, 0, 0, 0, time.UTC), `true`, true, false},
	{"pkg-1.1a1.tar.gz", "1.1a1", "2020-02-01T00:00:00Z", time.Date(2020, 2, 1, 0, 0, 0, 0, time.UTC), `""`, true, true},
	{"pkg-1.1.alpha.1-py3-none-any.whl", "1.1a1", "2020-02-02T00:00:00Z", time.Date(2020, 2, 2, 0, 0, 0, 0, time.UTC), `false`, false, true},
	// Neither a version that is not PEP 440, nor another format, nor another
	// project counts, so what else they say is not read.
	{"pkg-2004d.tar.gz", "", "yesterday", time.Time{}, `true`, false, false},
	{"pkg-3.0-py2.7.egg", "", "yesterday", time.Time{}, `false`, false, false},
	{"other-3.0.tar.gz", "", "yesterday", time.Time{}, `false`, false, false},
}

// listed are what a project may list as its versions, with the spelling each
// gives a version when it is not the one its files have: the first in the list. Versions with no files
// and ones that are not PEP 440 are listed too.
var listed = []struct {
	versions []string
	spelling map[string]string
}{
	{nil, nil},
	{[]string{"0.15", "69.3", "1.1a1", "2004d", "3.0", "0.15.1.post1"}, map[string]string{"69.3": "69.3"}},
	{[]string{"3.0", "1.1-ALPHA-1", "69.3.0", "69.3", "0.15.0"}, map[string]string{"69.3": "69.3.0", "1.1a1": "1.1-ALPHA-1", "0.15": "0.15.0"}},
}

func sortByVersion(rs []release.Release) {
	slices.SortFunc(rs, func(a, b release.Release) int { return strings.Compare(a.Version, b.Version) })
}

func indexOf(t *testing.T, versions []string, files []published, status string) []byte {
	t.Helper()
	docs := []map[string]any{}
	for _, f := range files {
		doc := map[string]any{"filename": f.filename, "upload-time": f.uploaded}
		if f.yankedField != "" {
			doc["yanked"] = json.RawMessage(f.yankedField)
		}
		docs = append(docs, doc)
	}
	index := map[string]any{"name": "pkg", "files": docs}
	if versions != nil {
		index["versions"] = versions
	}
	if status != "" {
		index["project-status"] = map[string]string{"status": status}
	}
	data, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Whichever files a project has, in either order, its versions are the ones
// its files hold, one for all the spellings of a version: published when the
// first of its files was, yanked when any of them is, and spelled as the
// project lists it, or as the first of its files has it, in normal form, when
// it does not.
func TestDecodeIndexGivesOneReleaseForEachVersionWithFiles(t *testing.T) {
	for mask := range 1 << len(publishedFiles) {
		var files []published
		for i, f := range publishedFiles {
			if mask>>i&1 == 1 {
				files = append(files, f)
			}
		}
		backward := slices.Clone(files)
		slices.Reverse(backward)
		for _, order := range [][]published{files, backward} {
			byVersion := map[string]release.Release{}
			for _, f := range order {
				if f.normal == "" {
					continue
				}
				version := strings.TrimSuffix(f.normal, ".0")
				r, seen := byVersion[version]
				if !seen {
					r.Version = f.normal
				}
				if !seen || f.at.Before(r.Published) {
					r.Published = f.at
				}
				r.Yanked = r.Yanked || f.yanked
				r.Prerelease = f.pre
				byVersion[version] = r
			}
			for _, l := range listed {
				var want []release.Release
				for version, r := range byVersion {
					if spelling, ok := l.spelling[version]; ok {
						r.Version = spelling
					}
					want = append(want, r)
				}
				sortByVersion(want)
				data := indexOf(t, l.versions, order, "")
				got, archived, err := DecodeIndex("pkg", data)
				if err != nil || archived {
					t.Fatalf("DecodeIndex(%s) = %v, %v", data, archived, err)
				}
				sortByVersion(got)
				if !slices.Equal(got, want) {
					t.Fatalf("DecodeIndex(%s) = %+v, want %+v", data, got, want)
				}
			}
		}
	}
}

// A project is archived when its status says so and in no other case, with
// files or without.
func TestDecodeIndexReadsWhetherTheProjectIsArchived(t *testing.T) {
	for _, status := range []string{"archived", "active", "quarantined", "deprecated", "Archived", ""} {
		for _, files := range [][]published{nil, publishedFiles[:1]} {
			rs, archived, err := DecodeIndex("pkg", indexOf(t, nil, files, status))
			if err != nil || archived != (status == "archived") || len(rs) != len(files) {
				t.Errorf("with status %q: archived = %v, %d releases, %v", status, archived, len(rs), err)
			}
		}
	}
}

// A file that counts and has a date that is not one is an error that names
// it, wherever it is among the others. So is a yanked field that is neither a
// boolean nor a reason, and a document that is not an index, which says what
// to do next.
func TestDecodeIndexRefusesWhatItCannotRead(t *testing.T) {
	good := publishedFiles[:4]
	for at := range len(good) + 1 {
		for _, stamp := range []string{"yesterday", "", "2020-01-01"} {
			files := slices.Insert(slices.Clone(good), at, published{filename: "pkg-9.0.tar.gz", uploaded: stamp})
			if _, _, err := DecodeIndex("pkg", indexOf(t, nil, files, "")); err == nil || !strings.HasPrefix(err.Error(), "pkg-9.0.tar.gz: ") {
				t.Errorf("with %q at %d: err = %v, want it to name the file", stamp, at, err)
			}
		}
		for _, field := range []string{"1", "[]", "{}"} {
			files := slices.Insert(slices.Clone(good), at, published{filename: "pkg-9.0.tar.gz", uploaded: good[0].uploaded, yankedField: field})
			if _, _, err := DecodeIndex("pkg", indexOf(t, nil, files, "")); err == nil {
				t.Errorf("with yanked %s at %d: no error", field, at)
			}
		}
	}
	for _, data := range []string{"", "not json", "<!DOCTYPE html>", "[]", `{"files": {}}`} {
		if got, _, err := DecodeIndex("pkg", []byte(data)); err == nil || !strings.HasSuffix(err.Error(), "; check the network, then retry") {
			t.Errorf("DecodeIndex(%s) = %v, %v; want an error with the next step", data, got, err)
		}
	}
}

// The status alone says whether there is a project: a 200 has one, even with
// no files in it, a 404 has none, and any other is an error, whatever the
// body holds. Only the body of a 200 is read, for the releases and for
// whether the project is archived, and a limit says the wait from now.
func TestReadIndexGoesByTheStatus(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	reset := strconv.FormatInt(now.Add(12*time.Minute).Unix(), 10)
	f := publishedFiles[0]
	one := []release.Release{{Version: f.normal, Published: f.at}}
	for _, body := range []struct {
		data     []byte
		want     []release.Release
		archived bool
		bad      bool
	}{
		{data: indexOf(t, nil, publishedFiles[:1], ""), want: one},
		{data: indexOf(t, nil, publishedFiles[:1], "archived"), want: one, archived: true},
		{data: indexOf(t, nil, nil, "")},
		{data: indexOf(t, nil, nil, "archived"), archived: true},
		{data: nil, bad: true},
		{data: []byte("<html>"), bad: true},
	} {
		for status := 100; status < 600; status++ {
			resp := fetch.Response{Status: status, Body: body.data, RateLimitRemaining: "0", RateLimitReset: reset}
			rs, archived, found, err := readIndex("pkg", resp, now)
			if status == 200 && !body.bad {
				if err != nil || !found || archived != body.archived || !slices.Equal(rs, body.want) {
					t.Errorf("HTTP 200 with %q = %v, %v, %v, %v; want %v", body.data, rs, archived, found, err, body.want)
				}
				continue
			}
			if rs != nil || archived || (err == nil) != (status == 404) || status != 200 && found {
				t.Errorf("HTTP %d with %q = %v, %v, %v, %v", status, body.data, rs, archived, found, err)
			}
			if status == 429 && (err == nil || err.Error() != "rate limited for 12m") {
				t.Errorf("HTTP 429 with %q: err = %v, want the wait", body.data, err)
			}
		}
	}
}

// Every spelling of a version finds the release listed under any spelling of
// it, and nothing else does. A version that is not PEP 440 finds nothing, even
// one spelled the same.
func TestFindMatchesEverySpellingOfAVersion(t *testing.T) {
	same := [][]string{
		{"2.32", "2.32.0", "v2.32.0", " 2.32"},
		{"1.0rc1", "1.0-RC-1", "1.0.0c1"},
		{"2.32.1", "2.32.1.0"},
		{"1.0", "1", "1.0.0"},
		{"1.0.post1", "1.0-1"},
	}
	for skipped := range len(same) + 1 {
		for spelling := range 2 {
			rs := []release.Release{{Version: "2004d"}}
			for i, versions := range same {
				if i != skipped {
					rs = append(rs, release.Release{Version: versions[spelling]})
				}
			}
			for i, versions := range same {
				for _, v := range versions {
					r, ok := Find(rs, v)
					if i == skipped {
						if ok || r != (release.Release{}) {
							t.Errorf("Find(%v, %q) = %v, %v; want nothing", rs, v, r, ok)
						}
					} else if !ok || r.Version != versions[spelling] {
						t.Errorf("Find(%v, %q) = %v, %v; want %q", rs, v, r, ok, versions[spelling])
					}
				}
			}
			for _, v := range []string{"2004d", "", "latest"} {
				if r, ok := Find(rs, v); ok || r != (release.Release{}) {
					t.Errorf("Find(%v, %q) = %v, %v; want nothing", rs, v, r, ok)
				}
			}
		}
	}
}
