package fetch

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The next page is found wherever it stands among the links of a header, and
// a header that has none, or that is not there, gives none.
func TestNextLinkFindsTheNextPageAmongTheLinks(t *testing.T) {
	rels := []string{"prev", "next", "last", "first"}
	page := func(rel string) string {
		return "https://api.github.com/repositories/1/releases?per_page=100&page=" + strconv.Itoa(1+slices.Index(rels, rel))
	}
	headers := [][]string{nil}
	for range len(rels) {
		for _, h := range slices.Clone(headers) {
			for _, rel := range rels {
				if !slices.Contains(h, rel) {
					headers = append(headers, append(slices.Clone(h), rel))
				}
			}
		}
	}
	for _, h := range headers {
		for _, space := range []string{" ", ""} {
			var links []string
			for _, rel := range h {
				links = append(links, "<"+page(rel)+">;"+space+`rel="`+rel+`"`)
			}
			header, want := strings.Join(links, ", "), ""
			if slices.Contains(h, "next") {
				want = page("next")
			}
			if got := NextLink(header); got != want {
				t.Errorf("NextLink(%q) = %q, want %q", header, got, want)
			}
		}
	}
}

// A 200 that is not the document says that, why, and what to do next, and
// keeps the cause.
func TestNotTheDocumentSaysTheCauseAndTheNextStep(t *testing.T) {
	for _, cause := range []error{errors.New("unexpected end of JSON input"), errors.New("a: b")} {
		got := NotTheDocument(cause)
		want := "HTTP 200 without the registry's document: " + cause.Error() + "; check the network, then retry"
		if got.Error() != want || !errors.Is(got, cause) {
			t.Errorf("NotTheDocument(%v) = %q, want %q", cause, got, want)
		}
	}
}

var now = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)

// limitHeaders are the values each of the three headers may have, with the
// wait they stand for, or none when they do not say one.
var (
	retryAfters = []struct{ header, wait string }{
		{"", ""}, {"30", "30s"}, {" 1 ", "1s"}, {"3600", "3600s"},
		{"0", ""}, {"-5", ""}, {"Wed, 21 Oct 2026 07:28:00 GMT", ""},
	}
	remainings = []string{"0", "", "12", "00"}
	resets     = []struct {
		in  time.Duration
		age string // none for a reset that is not to come
	}{
		{12 * time.Minute, "12m"}, {30 * time.Second, "30s"}, {time.Second, "1s"}, {2 * time.Hour, "2h"},
		{0, ""}, {-time.Minute, ""},
	}
)

func responses(status int) (out []Response, waits []string) {
	for _, after := range retryAfters {
		for _, remaining := range remainings {
			for _, reset := range resets {
				for _, header := range []string{strconv.FormatInt(now.Add(reset.in).Unix(), 10), "soon", ""} {
					wait := "; wait at least a minute"
					switch {
					case after.wait != "":
						wait = "; retry after " + after.wait
					case remaining == "0" && reset.age != "" && header != "soon" && header != "":
						wait = " for " + reset.age
					}
					out = append(out, Response{Status: status, RetryAfter: after.header, RateLimitRemaining: remaining, RateLimitReset: header})
					waits = append(waits, wait)
				}
			}
		}
	}
	return out, waits
}

// The wait is the one Retry-After gives, else the time to a reset that is
// still to come when nothing remains, else a minute.
func TestRateLimitedSaysTheWaitTheHeadersGive(t *testing.T) {
	resps, waits := responses(http.StatusForbidden)
	for i, resp := range resps {
		if got, want := RateLimited(resp, now), "rate limited"+waits[i]; got != want {
			t.Errorf("RateLimited(%+v) = %q, want %q", resp, got, want)
		}
	}
}

// Of every status, a 429 is a limit and says the wait, one from 500 up is the
// registry failing, and any other is a refusal, whatever the headers say.
func TestStatusErrorTellsALimitAFailureAndARefusalApart(t *testing.T) {
	for status := 100; status < 600; status++ {
		resps, waits := responses(status)
		for i, resp := range resps {
			want := fmt.Sprintf("unexpected HTTP %d; retry once, and if it persists the registry is rejecting the request", status)
			switch {
			case status == 429:
				want = "rate limited" + waits[i]
			case status >= 500:
				want = fmt.Sprintf("HTTP %d; the registry is failing, retry later", status)
			}
			if got := StatusError(resp, now).Error(); got != want {
				t.Fatalf("StatusError(%+v) = %q, want %q", resp, got, want)
			}
		}
	}
}
