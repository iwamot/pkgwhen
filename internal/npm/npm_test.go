package npm

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

// The packument of a package is one path segment under the registry, which
// reads back as the name, with the "@" of a scope as it is. A name npm does not
// allow is held whole too, so that it is not taken for a shorter one.
func TestURLHoldsTheNameAsOneSegment(t *testing.T) {
	names := []string{"fastq", "@types/node", "a.b-c_d", "@a-b/c.d"}
	for _, name := range slices.Clone(names) {
		for _, end := range []string{"#x", "?x=1", "%20", "%zz", "%", " ", "/", "/x", "\\", "~)('!*", "日本語"} {
			names = append(names, name+end)
		}
	}
	for _, name := range names {
		got := URL(name)
		segment, ok := strings.CutPrefix(got, "https://registry.npmjs.org/")
		if back, err := url.PathUnescape(segment); !ok || err != nil || back != name || strings.ContainsAny(segment, "/?#") {
			t.Errorf("URL(%q) = %q", name, got)
		}
		if strings.HasPrefix(name, "@") != strings.HasPrefix(segment, "@") {
			t.Errorf("URL(%q) = %q changes the @", name, got)
		}
	}
}

// prereleaseParts are versions put together from a core, a prerelease part,
// and build metadata, which may hold a dash of its own.
var (
	cores            = []string{"1.20.3", "0.0.0", "10.0.1"}
	prereleaseParts  = []string{"", "-0", "-beta.1", "-rc-1"}
	buildMetadata    = []string{"", "+20260906", "+build-1", "+a.b"}
	deprecatedValues = []struct {
		raw        string
		deprecated bool
	}{
		{"", false}, {`""`, false}, {"false", false}, {"null", false},
		{"true", true}, {`"use 1.21"`, true}, {`"false"`, true}, {`" "`, true},
	}
)

func TestIsPrereleaseLooksOnlyAtThePrereleasePart(t *testing.T) {
	for _, core := range cores {
		for _, pre := range prereleaseParts {
			for _, build := range buildMetadata {
				if got := IsPrerelease(core + pre + build); got != (pre != "") {
					t.Errorf("IsPrerelease(%q) = %v", core+pre+build, got)
				}
			}
		}
	}
}

func TestIsDeprecatedReadsWhetherThereIsANotice(t *testing.T) {
	for _, d := range deprecatedValues {
		if got := isDeprecated(json.RawMessage(d.raw)); got != d.deprecated {
			t.Errorf("isDeprecated(%s) = %v", d.raw, got)
		}
	}
}

// A packument gives one release for every version with a publish date,
// whatever else its time map holds, deprecated when it carries a notice. One
// with no version in it was unpublished where the time map says so.
func TestDecodeGivesTheVersionsWithADate(t *testing.T) {
	stamps := []struct {
		text string
		at   time.Time
	}{
		{"", time.Time{}}, // not in the time map
		{"2026-08-29T11:02:14.000Z", time.Date(2026, 8, 29, 11, 2, 14, 0, time.UTC)},
		{"2020-01-01T00:00:00.123Z", time.Date(2020, 1, 1, 0, 0, 0, 123000000, time.UTC)},
		{"2020-01-01T09:00:00+09:00", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
	type published struct {
		version map[string]json.RawMessage
		stamp   string
		want    release.Release
	}
	var all []published
	for i, d := range deprecatedValues {
		for j, s := range stamps {
			pre := prereleaseParts[(i+j)%len(prereleaseParts)]
			p := published{
				version: map[string]json.RawMessage{"dist": json.RawMessage("{}")},
				stamp:   s.text,
				want:    release.Release{Version: "1." + string(rune('0'+i)) + "." + string(rune('0'+j)) + pre, Published: s.at, Deprecated: d.deprecated, Prerelease: pre != ""},
			}
			if d.raw != "" {
				p.version["deprecated"] = json.RawMessage(d.raw)
			}
			all = append(all, p)
		}
	}
	for from := range all {
		for to := from; to <= len(all); to++ {
			versions := map[string]map[string]json.RawMessage{}
			times := map[string]any{"created": "2020-01-01T00:00:00.000Z", "modified": "not a time", "8.8.8": "2021-01-01T00:00:00.000Z"}
			unpublished := (from+to)%2 == 0
			if unpublished {
				times["unpublished"] = map[string]any{"time": "2021-11-10T07:33:29.166Z", "versions": []string{"8.8.8"}}
			}
			var want []release.Release
			for _, p := range all[from:to] {
				versions[p.want.Version] = p.version
				if p.stamp != "" {
					times[p.want.Version] = p.stamp
					want = append(want, p.want)
				}
			}
			data, err := json.Marshal(map[string]any{"versions": versions, "time": times})
			if err != nil {
				t.Fatal(err)
			}
			got, published, err := Decode(data)
			if err != nil {
				t.Fatalf("Decode(%s): %v", data, err)
			}
			if want := !unpublished || len(versions) > 0; published != want {
				t.Fatalf("Decode(%s) says published %v, want %v", data, published, want)
			}
			byVersion := func(a, b release.Release) int { return strings.Compare(a.Version, b.Version) }
			slices.SortFunc(got, byVersion)
			slices.SortFunc(want, byVersion)
			if !slices.EqualFunc(got, want, func(a, b release.Release) bool {
				same := a.Published.Equal(b.Published)
				a.Published, b.Published = time.Time{}, time.Time{}
				return same && a == b
			}) {
				t.Fatalf("Decode(%s) = %+v, want %+v", data, got, want)
			}
		}
	}
}

// A date that is not one is an error that names its version, wherever it is
// among the others, and so is a document that is not a packument, which
// says what to do next.
func TestDecodeRefusesWhatItCannotRead(t *testing.T) {
	for _, stamp := range []string{"yesterday", "", "2020-01-01", "2020-13-01T00:00:00Z"} {
		for _, bad := range []string{"1.0.0", "2.0.0", "3.0.0-rc.1"} {
			times := map[string]string{"1.0.0": "2020-01-01T00:00:00Z", "2.0.0": "2020-01-01T00:00:00Z", "3.0.0-rc.1": "2020-01-01T00:00:00Z"}
			times[bad] = stamp
			data, err := json.Marshal(map[string]any{"versions": map[string]any{"1.0.0": struct{}{}, "2.0.0": struct{}{}, "3.0.0-rc.1": struct{}{}}, "time": times})
			if err != nil {
				t.Fatal(err)
			}
			if got, _, err := Decode(data); err == nil || !strings.HasPrefix(err.Error(), "version "+bad+": ") {
				t.Errorf("Decode(%s) = %v, %v; want an error that names %s", data, got, err, bad)
			}
		}
	}
	for _, data := range []string{"[]", "", "not json", "<!DOCTYPE html>", `"x"`, `{"versions": []}`} {
		if got, _, err := Decode([]byte(data)); err == nil || !strings.HasSuffix(err.Error(), "; check the network, then retry") {
			t.Errorf("Decode(%s) = %v, %v; want an error with the next step", data, got, err)
		}
	}
}

// The status says whether there is a package: a 200 has one, even with no
// versions in it, unless it was unpublished whole, a 404 has none, and any other is an error, whatever the
// body holds. Only the body of a 200 is read, and a limit says the wait from
// now.
func TestReadPackumentGoesByTheStatus(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	reset := strconv.FormatInt(now.Add(12*time.Minute).Unix(), 10)
	for _, body := range []struct {
		data string
		want []release.Release
		bad  bool
		gone bool
	}{
		{data: `{"versions": {"1.0.0": {}}, "time": {"1.0.0": "2026-08-29T11:02:14.000Z"}}`,
			want: []release.Release{{Version: "1.0.0", Published: time.Date(2026, 8, 29, 11, 2, 14, 0, time.UTC)}}},
		{data: `{"versions": {}, "time": {}}`},
		{data: `{"time": {"0.0.0": "2021-11-10T07:23:07.849Z", "unpublished": {"time": "2021-11-10T07:33:29.166Z", "versions": ["0.0.0"]}}}`, gone: true},
		{data: `{"error": "Not found"}`},
		{data: "", bad: true},
		{data: "<html>", bad: true},
	} {
		for status := 100; status < 600; status++ {
			resp := fetch.Response{Status: status, Body: []byte(body.data), RateLimitRemaining: "0", RateLimitReset: reset}
			rs, found, err := readPackument(resp, now)
			if status == 200 && !body.bad {
				if err != nil || found == body.gone || !slices.Equal(rs, body.want) {
					t.Errorf("HTTP 200 with %q = %v, %v, %v; want %v", body.data, rs, found, err, body.want)
				}
				continue
			}
			if rs != nil || (err == nil) != (status == 404) || status != 200 && found {
				t.Errorf("HTTP %d with %q = %v, %v, %v", status, body.data, rs, found, err)
			}
			if status == 429 && (err == nil || err.Error() != "rate limited for 12m") {
				t.Errorf("HTTP 429 with %q: err = %v, want the wait", body.data, err)
			}
		}
	}
}
