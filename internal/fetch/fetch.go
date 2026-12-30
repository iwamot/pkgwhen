// Package fetch is the one place that talks HTTP. Each registry package
// builds its URLs and decodes the bodies; this package only moves bytes.
package fetch

import (
	"io"
	"net/http"
	"time"
)

var client = &http.Client{Timeout: 60 * time.Second}

// Get performs one GET. Gzip is negotiated by net/http on its own, which
// matters for npm packuments that run to megabytes. A status other than
// 200 is returned, not treated as an error, so callers can tell 404 apart.
func Get(url string, headers map[string]string) (Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("User-Agent", "pkgwhen (https://github.com/iwamot/pkgwhen)")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return Response{}, noAnswer(err)
	}
	// The body is read by then, so a failure to close it changes nothing.
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, cutShort(url, err)
	}
	return responseOf(resp.StatusCode, resp.Header, body), nil
}
