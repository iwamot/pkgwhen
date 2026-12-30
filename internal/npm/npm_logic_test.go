package npm

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/iwamot/pkgwhen/internal/fetch"
	"github.com/iwamot/pkgwhen/internal/release"
)

func TestURL(t *testing.T) {
	for _, tt := range []struct{ name, want string }{
		{"fastq", "https://registry.npmjs.org/fastq"},
		{"a.b-c_d", "https://registry.npmjs.org/a.b-c_d"},
		{"@types/node", "https://registry.npmjs.org/@types%2Fnode"},
		{"@a-b/c.d", "https://registry.npmjs.org/@a-b%2Fc.d"},
		{"a~!*'()", "https://registry.npmjs.org/a~%21%2A%27%28%29"},
		// What npm does not allow is asked for whole.
		{"react#x", "https://registry.npmjs.org/react%23x"},
		{"react?x=1", "https://registry.npmjs.org/react%3Fx=1"},
		{"react/x", "https://registry.npmjs.org/react%2Fx"},
		{"react%20", "https://registry.npmjs.org/react%2520"},
		{"%zz", "https://registry.npmjs.org/%25zz"},
		{"é ", "https://registry.npmjs.org/%C3%A9%20"},
		{"", "https://registry.npmjs.org/"},
	} {
		if got := URL(tt.name); got != tt.want {
			t.Errorf("URL(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

var (
	now  = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC) // 1788868800
	v100 = release.Release{Version: "1.0.0", Published: time.Date(2026, 8, 29, 11, 2, 14, 0, time.UTC)}
)

// The status says whether there is a package. Only the body of a 200 is read.
func TestReadPackument(t *testing.T) {
	for _, tt := range []struct {
		resp  fetch.Response
		now   time.Time
		want  []release.Release
		found bool
	}{
		{fetch.Response{Status: 200, Body: []byte(`{"versions": {"1.0.0": {}}, "time": {"1.0.0": "2026-08-29T11:02:14.000Z"}}`)}, now, []release.Release{v100}, true},
		{fetch.Response{Status: 200, Body: []byte(`{"versions": {}, "time": {}}`)}, now, nil, true},
		// Unpublished whole, which is as if it never was.
		{fetch.Response{Status: 200, Body: []byte(`{"time": {"0.0.0": "2021-11-10T07:23:07.849Z", "unpublished": {"time": "2021-11-10T07:33:29.166Z", "versions": ["0.0.0"]}}}`)}, now, nil, false},
		{fetch.Response{Status: 404, Body: []byte(`{"error": "Not found"}`)}, now, nil, false},
		{fetch.Response{Status: 404, Body: []byte(`{"versions": {"1.0.0": {}}, "time": {"1.0.0": "2026-08-29T11:02:14.000Z"}}`)}, now, nil, false},
	} {
		if got, found, err := readPackument(tt.resp, tt.now); err != nil || found != tt.found || !slices.Equal(got, tt.want) {
			t.Errorf("readPackument(%d %s) = %v, %v, %v; want %v, %v", tt.resp.Status, tt.resp.Body, got, found, err, tt.want, tt.found)
		}
	}
}

func TestReadPackumentRefuses(t *testing.T) {
	for _, tt := range []struct {
		resp fetch.Response
		now  time.Time
		want string
	}{
		{fetch.Response{Status: 200, Body: []byte(`<html>`)}, now, "HTTP 200 without the registry's document: invalid character '<' looking for beginning of value; check the network, then retry"},
		{fetch.Response{Status: 429, RateLimitRemaining: "0", RateLimitReset: "1788869520"}, now, "rate limited for 12m"},
		{fetch.Response{Status: 500}, now, "HTTP 500; the registry is failing, retry later"},
		{fetch.Response{Status: 405}, now, "unexpected HTTP 405; retry once, and if it persists the registry is rejecting the request"},
	} {
		if got, found, err := readPackument(tt.resp, tt.now); got != nil || found || err == nil || err.Error() != tt.want {
			t.Errorf("readPackument(%+v) = %v, %v, %v; want %q", tt.resp, got, found, err, tt.want)
		}
	}
}

func TestDecode(t *testing.T) {
	for _, tt := range []struct {
		data      []byte
		want      []release.Release
		published bool
	}{
		// In the order of their text, each with its own marks. The time map
		// also has what is not a version to list.
		{
			[]byte(`{
				"name": "typescript",
				"versions": {
					"2.0.0-beta": {"dist": {}},
					"1.10.0": {"deprecated": "use 2.0.0"},
					"1.9.0": {"deprecated": ""},
					"1.0.0+build-1": {"deprecated": false}
				},
				"time": {
					"created": "2020-01-01T00:00:00.000Z",
					"modified": "not a time",
					"1.0.0+build-1": "2020-01-01T00:00:00.123Z",
					"1.9.0": "2020-02-01T00:00:00.000Z",
					"1.10.0": "2020-01-02T00:00:00.000Z",
					"2.0.0-beta": "2020-01-03T00:00:00.000Z",
					"8.8.8": "2021-01-01T00:00:00.000Z"
				}
			}`),
			[]release.Release{
				{Version: "1.0.0+build-1", Published: time.Date(2020, 1, 1, 0, 0, 0, 123000000, time.UTC)},
				{Version: "1.10.0", Published: time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC), Deprecated: true},
				{Version: "1.9.0", Published: time.Date(2020, 2, 1, 0, 0, 0, 0, time.UTC)},
				{Version: "2.0.0-beta", Published: time.Date(2020, 1, 3, 0, 0, 0, 0, time.UTC), Prerelease: true},
			},
			true,
		},
		{[]byte(`{"versions": {"1.0.0": {}}, "time": {"1.0.0": "2026-08-29T20:02:14+09:00"}}`), []release.Release{v100}, true},
		// No date for one version, or for any.
		{[]byte(`{"versions": {"0.9.0": {}, "0.9.1": {}, "1.0.0": {}}, "time": {"0.9.1": null, "1.0.0": "2026-08-29T11:02:14.000Z"}}`), []release.Release{v100}, true},
		{[]byte(`{"versions": {"1.0.0": {}}}`), nil, true},
		// Nothing to list.
		{[]byte(`{"versions": {}, "time": {"created": "2020-01-01T00:00:00.000Z"}}`), nil, true},
		{[]byte(`{}`), nil, true},
		// Unpublished whole, and published again since.
		{[]byte(`{"time": {"1.0.0": "2020-01-01T00:00:00.000Z", "unpublished": {"time": "2021-11-10T07:33:29.166Z", "versions": ["1.0.0"]}}}`), nil, false},
		{
			[]byte(`{"versions": {"1.0.0": {}}, "time": {"1.0.0": "2026-08-29T11:02:14.000Z", "unpublished": {"time": "2021-11-10T07:33:29.166Z", "versions": ["0.0.0"]}}}`),
			[]release.Release{v100}, true,
		},
	} {
		if got, published, err := Decode(tt.data); err != nil || published != tt.published || !slices.Equal(got, tt.want) {
			t.Errorf("Decode(%s) = %v, %v, %v; want %v, %v", tt.data, got, published, err, tt.want, tt.published)
		}
	}
}

func TestDecodeRefuses(t *testing.T) {
	for _, tt := range []struct {
		data []byte
		want string
	}{
		{nil, "HTTP 200 without the registry's document: unexpected end of JSON input; check the network, then retry"},
		{[]byte(`<!DOCTYPE html>`), "HTTP 200 without the registry's document: invalid character '<' looking for beginning of value; check the network, then retry"},
		{[]byte(`[]`), "HTTP 200 without the registry's document: json: cannot unmarshal array into Go value of type npm.packument; check the network, then retry"},
		// The first version, by its text, that cannot be read is the one named.
		{
			[]byte(`{"versions": {"3.0.0": {}, "2.0.0": {}, "1.0.0": {}}, "time": {"1.0.0": "2020-01-01T00:00:00Z", "2.0.0": "yesterday", "3.0.0": ""}}`),
			`version 2.0.0: parsing time "yesterday" as "2006-01-02T15:04:05Z07:00": cannot parse "yesterday" as "2006"`,
		},
	} {
		if got, published, err := Decode(tt.data); got != nil || published || err == nil || err.Error() != tt.want {
			t.Errorf("Decode(%s) = %v, %v, %v; want %q", tt.data, got, published, err, tt.want)
		}
	}
}

func TestIsDeprecated(t *testing.T) {
	for _, tt := range []struct {
		raw  json.RawMessage
		want bool
	}{
		{json.RawMessage(`"use 1.21"`), true},
		{json.RawMessage(`" "`), true},
		{json.RawMessage(`"false"`), true},
		{json.RawMessage(`true`), true},
		// How npm takes a deprecation back, and the ways to have none.
		{json.RawMessage(`""`), false},
		{json.RawMessage(`false`), false},
		{json.RawMessage(`null`), false},
		{nil, false},
	} {
		if got := isDeprecated(tt.raw); got != tt.want {
			t.Errorf("isDeprecated(%s) = %v, want %v", tt.raw, got, tt.want)
		}
	}
}

func TestIsPrerelease(t *testing.T) {
	for _, tt := range []struct {
		version string
		want    bool
	}{
		// The examples of semver.org, items 9 and 10.
		{"1.0.0-alpha", true},
		{"1.0.0-alpha.1", true},
		{"1.0.0-0.3.7", true},
		{"1.0.0-x.7.z.92", true},
		{"1.0.0-x-y-z.--", true},
		{"1.0.0-alpha+001", true},
		{"1.0.0+20130313144700", false},
		{"1.0.0-beta+exp.sha.5114f85", true},
		{"1.0.0+21AF26D3----117B344092BD", false},
		// Versions on npm.
		{"1.20.3", false},
		{"0.8.1-1", true},
		{"7.21.4-esm.4", true},
		{"1.6.0-dev.20150723", true},
		{"", false},
	} {
		if got := IsPrerelease(tt.version); got != tt.want {
			t.Errorf("IsPrerelease(%q) = %v, want %v", tt.version, got, tt.want)
		}
	}
}
