package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"
)

func TestResponseOf(t *testing.T) {
	for _, tt := range []struct {
		status  int
		headers http.Header
		body    []byte
		want    Response
	}{
		{200, nil, nil, Response{Status: 200}},
		{200, http.Header{"Content-Type": {"text/html"}, "X-Ratelimit-Limit": {"60"}}, []byte("<html>"), Response{Status: 200, Body: []byte("<html>")}},
		{
			200,
			http.Header{"Link": {`<https://api.github.com/repositories/1/releases?per_page=100&page=2>; rel="next"`}, "X-Ratelimit-Remaining": {"58"}, "X-Ratelimit-Reset": {"1788868800"}},
			[]byte("[]"),
			Response{Status: 200, Body: []byte("[]"), Next: "https://api.github.com/repositories/1/releases?per_page=100&page=2", RateLimitRemaining: "58", RateLimitReset: "1788868800"},
		},
		{429, http.Header{"Retry-After": {"30"}}, []byte("slow down"), Response{Status: 429, Body: []byte("slow down"), RetryAfter: "30"}},
		// Of a header that is sent twice the first counts, and one without a
		// value says nothing.
		{403, http.Header{"Retry-After": {"30", "60"}, "X-Ratelimit-Remaining": {}}, nil, Response{Status: 403, RetryAfter: "30"}},
	} {
		if got := responseOf(tt.status, tt.headers, tt.body); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("responseOf(%d, %v, %q) = %+v, want %+v", tt.status, tt.headers, tt.body, got, tt.want)
		}
	}
}

func TestNoAnswer(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want string
	}{
		{
			errors.New(`Get "https://pypi.org/simple/six/": dial tcp: lookup pypi.org: no such host`),
			`Get "https://pypi.org/simple/six/": dial tcp: lookup pypi.org: no such host; check the network, then retry`,
		},
		{context.DeadlineExceeded, "context deadline exceeded; check the network, then retry"},
		{errors.New("a: %b"), "a: %b; check the network, then retry"},
	} {
		if got := noAnswer(tt.err); got.Error() != tt.want {
			t.Errorf("noAnswer(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

func TestCutShort(t *testing.T) {
	for _, tt := range []struct {
		url  string
		err  error
		want string
	}{
		{"https://registry.npmjs.org/react", io.ErrUnexpectedEOF, "reading https://registry.npmjs.org/react: unexpected EOF; check the network, then retry"},
		{"https://registry.npmjs.org/a%20b", errors.New("a: %b"), "reading https://registry.npmjs.org/a%20b: a: %b; check the network, then retry"},
	} {
		if got := cutShort(tt.url, tt.err); got.Error() != tt.want {
			t.Errorf("cutShort(%q, %v) = %q, want %q", tt.url, tt.err, got, tt.want)
		}
	}
}

func TestNextLink(t *testing.T) {
	for _, tt := range []struct{ header, want string }{
		{"", ""},
		// The first page, one between, and the last, as GitHub sends them.
		{
			`<https://api.github.com/repositories/212613049/releases?per_page=100&page=2>; rel="next", <https://api.github.com/repositories/212613049/releases?per_page=100&page=3>; rel="last"`,
			"https://api.github.com/repositories/212613049/releases?per_page=100&page=2",
		},
		{
			`<https://api.github.com/x?page=1>; rel="prev", <https://api.github.com/x?page=3>; rel="next", <https://api.github.com/x?page=9>; rel="last", <https://api.github.com/x?page=1>; rel="first"`,
			"https://api.github.com/x?page=3",
		},
		{`<https://api.github.com/x?page=2>; rel="prev", <https://api.github.com/x?page=1>; rel="first"`, ""},
		// The space is optional.
		{`<https://api.github.com/x?page=1>;rel="prev",<https://api.github.com/x?page=3>;rel="next"`, "https://api.github.com/x?page=3"},
		// Not a link.
		{`rel="next"`, ""},
		{`<>; rel="next"`, ""},
		{"next", ""},
	} {
		if got := NextLink(tt.header); got != tt.want {
			t.Errorf("NextLink(%q) = %q, want %q", tt.header, got, tt.want)
		}
	}
}

var now = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC) // 1788868800

func TestStatusError(t *testing.T) {
	for _, tt := range []struct {
		resp Response
		now  time.Time
		want string
	}{
		{Response{Status: 429}, now, "rate limited; wait at least a minute"},
		{Response{Status: 429, RetryAfter: "30"}, now, "rate limited; retry after 30s"},
		{Response{Status: 429, RateLimitRemaining: "0", RateLimitReset: "1788869520"}, now, "rate limited for 12m"},
		{Response{Status: 500}, now, "HTTP 500; the registry is failing, retry later"},
		{Response{Status: 503, RetryAfter: "30"}, now, "HTTP 503; the registry is failing, retry later"},
		{Response{Status: 599}, now, "HTTP 599; the registry is failing, retry later"},
		{Response{Status: 499}, now, "unexpected HTTP 499; retry once, and if it persists the registry is rejecting the request"},
		{Response{Status: 403, RetryAfter: "30"}, now, "unexpected HTTP 403; retry once, and if it persists the registry is rejecting the request"},
		{Response{Status: 428}, now, "unexpected HTTP 428; retry once, and if it persists the registry is rejecting the request"},
		{Response{Status: 430}, now, "unexpected HTTP 430; retry once, and if it persists the registry is rejecting the request"},
		{Response{Status: 304}, now, "unexpected HTTP 304; retry once, and if it persists the registry is rejecting the request"},
		{Response{}, now, "unexpected HTTP 0; retry once, and if it persists the registry is rejecting the request"},
	} {
		if got := StatusError(tt.resp, tt.now); got.Error() != tt.want {
			t.Errorf("StatusError(%+v, %v) = %q, want %q", tt.resp, tt.now, got, tt.want)
		}
	}
}

func TestNotTheDocument(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want string
	}{
		{errors.New("unexpected end of JSON input"), "HTTP 200 without the registry's document: unexpected end of JSON input; check the network, then retry"},
		{fmt.Errorf("a: %w", io.EOF), "HTTP 200 without the registry's document: a: EOF; check the network, then retry"},
	} {
		if got := NotTheDocument(tt.err); got.Error() != tt.want {
			t.Errorf("NotTheDocument(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

// GitHub documents Retry-After first, then the reset when nothing remains,
// and otherwise at least a minute.
func TestRateLimited(t *testing.T) {
	for _, tt := range []struct {
		resp Response
		now  time.Time
		want string
	}{
		{Response{RetryAfter: "30"}, now, "rate limited; retry after 30s"},
		{Response{RetryAfter: " 1 "}, now, "rate limited; retry after 1s"},
		{Response{RetryAfter: "3600", RateLimitRemaining: "0", RateLimitReset: "1788869520"}, now, "rate limited; retry after 3600s"},
		{Response{RateLimitRemaining: "0", RateLimitReset: "1788869520"}, now, "rate limited for 12m"},
		{Response{RateLimitRemaining: "0", RateLimitReset: " 1788868801 "}, now, "rate limited for 1s"},
		// A date, which HTTP also allows, or no wait at all, leaves it to the reset.
		{Response{RetryAfter: "Tue, 08 Sep 2026 12:01:00 GMT", RateLimitRemaining: "0", RateLimitReset: "1788869520"}, now, "rate limited for 12m"},
		{Response{RetryAfter: "0", RateLimitRemaining: "0", RateLimitReset: "1788869520"}, now, "rate limited for 12m"},
		// None of these gives a wait.
		{Response{}, now, "rate limited; wait at least a minute"},
		{Response{RetryAfter: "-5"}, now, "rate limited; wait at least a minute"},
		{Response{RetryAfter: "1.5"}, now, "rate limited; wait at least a minute"},
		{Response{RateLimitRemaining: "12", RateLimitReset: "1788869520"}, now, "rate limited; wait at least a minute"},
		{Response{RateLimitReset: "1788869520"}, now, "rate limited; wait at least a minute"},
		{Response{RateLimitRemaining: "0"}, now, "rate limited; wait at least a minute"},
		{Response{RateLimitRemaining: "0", RateLimitReset: "soon"}, now, "rate limited; wait at least a minute"},
		{Response{RateLimitRemaining: "0", RateLimitReset: "99999999999999999999"}, now, "rate limited; wait at least a minute"},
		{Response{RateLimitRemaining: "0", RateLimitReset: "1788868800"}, now, "rate limited; wait at least a minute"},
		{Response{RateLimitRemaining: "0", RateLimitReset: "1788868799"}, now, "rate limited; wait at least a minute"},
	} {
		if got := RateLimited(tt.resp, tt.now); got != tt.want {
			t.Errorf("RateLimited(%+v, %v) = %q, want %q", tt.resp, tt.now, got, tt.want)
		}
	}
}

func TestWaitText(t *testing.T) {
	for _, tt := range []struct {
		wait time.Duration
		want string
	}{
		{0, "0s"},
		{time.Nanosecond, "1s"},
		{time.Second, "1s"},
		{29*time.Second + 500*time.Millisecond, "30s"},
		{59 * time.Second, "59s"},
		{time.Minute, "1m"},
		{time.Minute + time.Nanosecond, "2m"},
		{12 * time.Minute, "12m"},
		{12*time.Minute + time.Second, "13m"},
		// The most GitHub's hourly limit can ask for.
		{time.Hour, "60m"},
	} {
		if got := waitText(tt.wait); got != tt.want {
			t.Errorf("waitText(%v) = %q, want %q", tt.wait, got, tt.want)
		}
	}
}
