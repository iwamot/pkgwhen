package fetch

import (
	"errors"
	"fmt"
	"math"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Response is what a GET came back with. Next is the URL of the following
// page when the server sent a Link header with rel="next", else empty. The
// three rate-limit fields are the headers as sent, else empty: GitHub uses
// RateLimitRemaining to say that a 403 is a limit, and answers with either
// RateLimitReset (an epoch second) or RetryAfter (seconds to wait).
type Response struct {
	Status             int
	Body               []byte
	Next               string
	RateLimitRemaining string
	RateLimitReset     string
	RetryAfter         string
}

// responseOf keeps what is read of a response.
func responseOf(status int, headers map[string][]string, body []byte) Response {
	header := textproto.MIMEHeader(headers)
	return Response{
		Status:             status,
		Body:               body,
		Next:               NextLink(header.Get("Link")),
		RateLimitRemaining: header.Get("X-RateLimit-Remaining"),
		RateLimitReset:     header.Get("X-RateLimit-Reset"),
		RetryAfter:         header.Get("Retry-After"),
	}
}

// noAnswer words a request that no server answered. err names the URL.
func noAnswer(err error) error {
	return fmt.Errorf("%w; check the network, then retry", err)
}

// cutShort words an answer from url whose body did not arrive whole.
func cutShort(url string, err error) error {
	return fmt.Errorf("reading %s: %w; check the network, then retry", url, err)
}

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// NextLink pulls the rel="next" URL out of a Link header, or returns "".
func NextLink(header string) string {
	m := nextLink.FindStringSubmatch(header)
	if m == nil {
		return ""
	}
	return m[1]
}

// StatusError words a response that is neither the document nor a 404, so
// that the line says what to do next: a 429 is a rate limit and carries the
// wait, a 5xx is the registry failing and worth another call, and anything
// else is the registry refusing this request, where a second try is the
// most that helps. Registries with a token of their own wrap this to speak
// about the token first.
func StatusError(resp Response, now time.Time) error {
	if resp.Status == 429 {
		return errors.New(RateLimited(resp, now))
	}
	if resp.Status >= 500 {
		return fmt.Errorf("HTTP %d; the registry is failing, retry later", resp.Status)
	}
	return fmt.Errorf("unexpected HTTP %d; retry once, and if it persists the registry is rejecting the request", resp.Status)
}

// NotTheDocument words a 200 whose body is not the document asked for, given
// why it could not be read. A proxy's or a login page comes back that way,
// and so does a registry that answers with an empty body for a moment.
func NotTheDocument(err error) error {
	return fmt.Errorf("HTTP 200 without the registry's document: %w; check the network, then retry", err)
}

// RateLimited says how long to wait. GitHub sends Retry-After for the
// short-term limit and X-RateLimit-Reset for the hourly one, so whichever
// arrived decides the wording; with neither, or with a reset that has
// already passed, the docs say to wait a minute. The wait is relative
// because the rest of the output is, and a caller reading it may not know
// the current time.
func RateLimited(resp Response, now time.Time) string {
	if s, err := strconv.Atoi(strings.TrimSpace(resp.RetryAfter)); err == nil && s > 0 {
		return fmt.Sprintf("rate limited; retry after %ds", s)
	}
	if resp.RateLimitRemaining == "0" {
		if sec, err := strconv.ParseInt(strings.TrimSpace(resp.RateLimitReset), 10, 64); err == nil {
			if reset := time.Unix(sec, 0).UTC(); reset.After(now) {
				return "rate limited for " + waitText(reset.Sub(now))
			}
		}
	}
	return "rate limited; wait at least a minute"
}

// waitText is d in minutes, or in seconds below one. It is rounded up, since
// a retry before the wait is over is refused again.
func waitText(d time.Duration) string {
	if d >= time.Minute {
		return fmt.Sprintf("%.0fm", math.Ceil(d.Minutes()))
	}
	return fmt.Sprintf("%.0fs", math.Ceil(d.Seconds()))
}
