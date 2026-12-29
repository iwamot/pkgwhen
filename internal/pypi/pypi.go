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

type yanked bool

// UnmarshalJSON reads PEP 592's field, which is false, true, or the reason
// the file was yanked.
func (y *yanked) UnmarshalJSON(data []byte) error {
	var b bool
	if json.Unmarshal(data, &b) == nil {
		*y = yanked(b)
		return nil
	}
	var reason string
	if err := json.Unmarshal(data, &reason); err != nil {
		return err
	}
	*y = true
	return nil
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
	name = normalizeName(name)
	if stem, isWheel := strings.CutSuffix(filename, ".whl"); isWheel {
		// name-version(-build)?-python-abi-platform(-variant)?
		parts := strings.Split(stem, "-")
		if len(parts) < 5 || len(parts) > 7 || normalizeName(parts[0]) != name {
			return "", false
		}
		return parts[1], true
	}
	stem, ok := sdistStem(filename)
	// The name is matched by length, since the version can hold a dash.
	if !ok || len(stem) <= len(name)+1 || stem[len(name)] != '-' || !sameName(stem[:len(name)], name) {
		return "", false
	}
	return stem[len(name)+1:], true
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

// find is where v sits in the table, which holds it.
func (t versionTable) find(v pep440.Version) int {
	i, _ := slices.BinarySearchFunc(t, v, func(p parsed, v pep440.Version) int { return p.version.Compare(v) })
	return i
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
	slices.SortStableFunc(t, func(a, b parsed) int { return a.version.Compare(b.version) })
	return slices.CompactFunc(t, func(a, b parsed) bool { return a.version.Equal(b.version) })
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

// DecodeIndex turns the project's Simple Index document into releases.
// Files uv would not read, and versions that are not PEP 440, are left out,
// and so are versions with no files. archived is true when PEP 792 marks
// the project archived, which blocks new uploads.
func DecodeIndex(name string, data []byte) (rs []release.Release, archived bool, err error) {
	var idx index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, false, fetch.NotTheDocument(err)
	}
	type counted struct {
		file    file
		version pep440.Version
	}
	labels := idx.Versions
	var files []counted
	for _, f := range idx.Files {
		s, ok := fileVersion(f.Filename, name)
		if !ok {
			continue
		}
		v, err := pep440.Parse(s)
		if err != nil {
			continue
		}
		files = append(files, counted{f, v})
		labels = append(labels, v.String())
	}
	table := newVersionTable(labels)
	byIndex := map[int]*release.Release{}
	for _, c := range files {
		i := table.find(c.version)
		t, err := time.Parse(time.RFC3339Nano, c.file.UploadTime)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", c.file.Filename, err)
		}
		r, seen := byIndex[i]
		if !seen {
			r = &release.Release{Version: table[i].label, Published: t, Prerelease: table[i].version.IsPreRelease()}
			byIndex[i] = r
		}
		if t.Before(r.Published) {
			r.Published = t
		}
		if c.file.Yanked {
			r.Yanked = true
		}
	}
	rs = make([]release.Release, 0, len(byIndex))
	for _, r := range byIndex {
		rs = append(rs, *r)
	}
	return rs, idx.ProjectStatus.Status == "archived", nil
}

// Find is the release whose version equals v under PEP 440, so that 2.32
// finds 2.32.0. A v that is not PEP 440 finds nothing.
func Find(rs []release.Release, v string) (r release.Release, ok bool) {
	want, err := pep440.Parse(v)
	if err != nil {
		return release.Release{}, false
	}
	for _, c := range rs {
		if got, err := pep440.Parse(c.Version); err == nil && got.Equal(want) {
			return c, true
		}
	}
	return release.Release{}, false
}
