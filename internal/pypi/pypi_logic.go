// Package pypi reads pypi.org's Simple Index in its JSON form.
//
// Versions are read from file names the way uv reads them: wheels and
// source distributions count, older formats such as eggs do not, and two
// spellings of the same PEP 440 version are one version. A version's publish
// date is the earliest upload among its files, which is what uv's
// exclude-newer effectively uses, since it filters file by file. A version
// is yanked when any of its files is, which is how Renovate reads it.
package pypi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	pep440 "github.com/aquasecurity/go-pep440-version"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

// readYanked reads PEP 592's field, which is false, true, or the reason the
// file was yanked.
func readYanked(data []byte) (bool, error) {
	var b bool
	if json.Unmarshal(data, &b) == nil {
		return b, nil
	}
	var reason string
	if err := json.Unmarshal(data, &reason); err != nil {
		return false, err
	}
	return true, nil
}

type file struct {
	Filename   string `json:"filename"`
	UploadTime string `json:"upload-time"`
	Yanked     yanked `json:"yanked"`
}

type index struct {
	Files         []file   `json:"files"`
	Versions      []string `json:"versions"`
	ProjectStatus struct {
		Status string `json:"status"`
	} `json:"project-status"`
}

var nameSeparators = regexp.MustCompile(`[-_.]+`)

func normalizeName(name string) string {
	return nameSeparators.ReplaceAllString(strings.ToLower(name), "-")
}

// IndexURL is the project's page on the Simple Index. The name is escaped as
// one path segment: a "#" or a "?" would otherwise end the path and ask for a
// shorter name that may exist.
func IndexURL(name string) string {
	return "https://pypi.org/simple/" + url.PathEscape(normalizeName(name)) + "/"
}

// sdistExtensions are the source distribution formats uv reads. The
// compressed tarballs come first so that .tar.gz is not cut as .gz; their
// .tar part is matched regardless of case, as uv does.
var (
	tarballCompressions = []string{".gz", ".bz2", ".xz", ".lz", ".lzma", ".zst"}
	sdistExtensions     = []string{".zip", ".tar", ".tgz", ".tbz", ".txz", ".tlz"}
)

// sdistStem is filename without its source distribution extension.
func sdistStem(filename string) (stem string, ok bool) {
	for _, c := range tarballCompressions {
		if rest, found := strings.CutSuffix(filename, c); found && len(rest) >= 4 && strings.EqualFold(rest[len(rest)-4:], ".tar") {
			return rest[:len(rest)-4], true
		}
	}
	for _, ext := range sdistExtensions {
		if stem, found := strings.CutSuffix(filename, ext); found {
			return stem, true
		}
	}
	return "", false
}

// fileVersion is the version in a distribution's file name, as uv reads it
// for the project name. ok is false for a file uv does not count: another
// format, or a name that belongs to another project.
func fileVersion(filename, name string) (v string, ok bool) {
	normalized := normalizeName(name)
	if stem, ok := strings.CutSuffix(filename, ".whl"); ok {
		return wheelVersion(stem, normalized)
	}
	if stem, ok := sdistStem(filename); ok {
		return sdistVersion(stem, normalized)
	}
	return "", false
}

// wheelVersion is the version in a wheel's file name without its extension,
// which is name-version(-build)?-python-abi-platform(-variant)?.
func wheelVersion(stem, normalized string) (v string, ok bool) {
	parts := strings.Split(stem, "-")
	if len(parts) < 5 || len(parts) > 7 || normalizeName(parts[0]) != normalized {
		return "", false
	}
	return parts[1], true
}

// sdistVersion is the version in a source distribution's file name without
// its extension, which is name-version. The name is matched by length, since
// the version can hold a dash.
func sdistVersion(stem, normalized string) (v string, ok bool) {
	at := len(normalized)
	if len(stem) <= at+1 || stem[at] != '-' || !sameName(stem[:at], normalized) {
		return "", false
	}
	return stem[at+1:], true
}

// sameName compares a name as written in a file name with a normalized
// one, byte for byte: case aside, _ and . stand for -.
func sameName(written, normalized string) bool {
	if len(written) != len(normalized) {
		return false
	}
	for i := 0; i < len(written); i++ {
		c := written[i]
		switch {
		case c >= 'A' && c <= 'Z':
			c += 'a' - 'A'
		case c == '_' || c == '.':
			c = '-'
		}
		if c != normalized[i] {
			return false
		}
	}
	return true
}

type parsed struct {
	version pep440.Version
	// label is how the version is shown: as the project lists it, or in
	// normal form when only a file names it.
	label string
}

// versionTable sorts versions by PEP 440 order, so that one spelling can be
// looked up for another.
type versionTable []parsed

// compareVersions orders versions as PEP 440 does. The zero Version, which
// names none and which the parser does not compare, comes before every other.
func compareVersions(a, b pep440.Version) int {
	aIsZero, bIsZero := a.String() == "", b.String() == ""
	switch {
	case aIsZero && bIsZero:
		return 0
	case aIsZero:
		return -1
	case bIsZero:
		return 1
	}
	return a.Compare(b)
}

// find is where v sits in the table. ok is false when the table does not hold
// it.
func (t versionTable) find(v pep440.Version) (i int, ok bool) {
	return slices.BinarySearchFunc(t, v, func(p parsed, v pep440.Version) int { return compareVersions(p.version, v) })
}

// newVersionTable keeps the first spelling of each version, so a version
// the project lists keeps the label it is listed under.
func newVersionTable(labels []string) versionTable {
	var t versionTable
	for _, l := range labels {
		v, err := pep440.Parse(l)
		if err != nil {
			continue
		}
		t = append(t, parsed{v, l})
	}
	slices.SortStableFunc(t, func(a, b parsed) int { return compareVersions(a.version, b.version) })
	return slices.CompactFunc(t, func(a, b parsed) bool { return compareVersions(a.version, b.version) == 0 })
}

// readIndex turns the answer for the project name into releases, and whether
// the project is archived. found is false when PyPI has no such project.
func readIndex(name string, resp fetch.Response, now time.Time) (rs []release.Release, archived, found bool, err error) {
	switch resp.Status {
	case 200:
		rs, archived, err = DecodeIndex(name, resp.Body)
		return rs, archived, true, err
	case 404:
		return nil, false, false, nil
	default:
		return nil, false, false, fetch.StatusError(resp, now)
	}
}

// DecodeIndex turns the project's Simple Index document into releases, in
// PEP 440 order. Files uv would not read, and versions that are not PEP 440,
// are left out, and so are versions with no files. archived is true when
// PEP 792 marks the project archived, which blocks new uploads.
func DecodeIndex(name string, data []byte) (rs []release.Release, archived bool, err error) {
	var idx index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, false, fetch.NotTheDocument(err)
	}
	us, err := uploads(name, idx.Files)
	if err != nil {
		return nil, false, err
	}
	return releases(newVersionTable(labels(idx.Versions, us)), us), idx.ProjectStatus.Status == "archived", nil
}

// upload is a file that counts, with what it says about its version.
type upload struct {
	version   pep440.Version
	published time.Time
	yanked    bool
}

// uploads are the files of the project name that count.
func uploads(name string, files []file) ([]upload, error) {
	var us []upload
	for _, f := range files {
		u, counts, err := readFile(name, f)
		if err != nil {
			return nil, err
		}
		if counts {
			us = append(us, u)
		}
	}
	return us, nil
}

// readFile reads one file of the project name. counts is false when uv would
// not read it, or its version is not PEP 440: what else it says is not looked
// at then.
func readFile(name string, f file) (u upload, counts bool, err error) {
	text, ok := fileVersion(f.Filename, name)
	if !ok {
		return upload{}, false, nil
	}
	v, err := pep440.Parse(text)
	if err != nil {
		return upload{}, false, nil
	}
	t, err := time.Parse(time.RFC3339Nano, f.UploadTime)
	if err != nil {
		return upload{}, false, fmt.Errorf("%s: %w", f.Filename, err)
	}
	return upload{version: v, published: t.UTC(), yanked: bool(f.Yanked)}, true, nil
}

// labels are the versions as the project lists them, and then in normal form
// as its files name them.
func labels(listed []string, us []upload) []string {
	out := slices.Clone(listed)
	for _, u := range us {
		out = append(out, u.version.String())
	}
	return out
}

// releases gives one release for each version in table that has uploads.
func releases(table versionTable, us []upload) []release.Release {
	ofVersion := make([][]upload, len(table))
	for _, u := range us {
		if i, ok := table.find(u.version); ok {
			ofVersion[i] = append(ofVersion[i], u)
		}
	}
	var rs []release.Release
	for i, p := range table {
		if len(ofVersion[i]) > 0 {
			rs = append(rs, releaseOf(p, ofVersion[i]))
		}
	}
	return rs
}

// releaseOf is the version p with what its uploads say: published when the
// first of them was, and yanked when any of them is.
func releaseOf(p parsed, us []upload) release.Release {
	r := release.Release{Version: p.label, Prerelease: p.version.IsPreRelease()}
	for i, u := range us {
		if i == 0 || u.published.Before(r.Published) {
			r.Published = u.published
		}
		r.Yanked = r.Yanked || u.yanked
	}
	return r
}

// Find is the release whose version equals v under PEP 440, so that 2.32
// finds 2.32.0. A v that is not PEP 440 finds nothing.
func Find(rs []release.Release, v string) (r release.Release, ok bool) {
	want, err := pep440.Parse(v)
	if err != nil {
		return release.Release{}, false
	}
	for _, c := range rs {
		if got, err := pep440.Parse(c.Version); err == nil && compareVersions(got, want) == 0 {
			return c, true
		}
	}
	return release.Release{}, false
}
