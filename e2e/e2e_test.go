// Package e2e exercises the compiled pkgwhen binary as a subprocess. The
// other packages test pure functions only; these tests build the actual
// artifact and verify exit codes and stdout/stderr routing through a real
// os.Exec boundary. TestPublished and TestList use the network: they ask PyPI,
// npm, and GitHub themselves.
package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var binPath string

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "pkgwhen-e2e-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, "TestMain: mkdir:", err)
		os.Exit(2)
	}
	binPath = filepath.Join(tmp, "pkgwhen")
	out, buildErr := exec.Command("go", "build", "-o", binPath, "..").CombinedOutput()
	if buildErr != nil {
		fmt.Fprintf(os.Stderr, "TestMain: go build failed: %v\n%s", buildErr, out)
		os.RemoveAll(tmp)
		os.Exit(2)
	}
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}

type result struct {
	stdout   string
	stderr   string
	exitCode int
}

// runBin runs the binary. A run is given longer than the minute the binary
// allows one request, so that a registry that never answers is reported in
// the binary's own words.
func runBin(t *testing.T, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	var so, se bytes.Buffer
	cmd.Stdout = &so
	cmd.Stderr = &se
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("%v did not finish in time", args)
	}
	if err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); !ok {
			t.Fatalf("run %v: %v", args, err)
		}
	}
	return result{stdout: so.String(), stderr: se.String(), exitCode: cmd.ProcessState.ExitCode()}
}

func TestAboutPkgwhen(t *testing.T) {
	for option, start := range map[string]string{"--help": "pkgwhen — ", "--version": "", "--instructions": "To find which versions"} {
		r := runBin(t, option)
		if r.exitCode != 0 || !strings.HasPrefix(r.stdout, start) || strings.TrimSpace(r.stdout) == "" || r.stderr != "" {
			t.Errorf("%s = %+v", option, r)
		}
	}
}

// TestPublished asks each real registry when one old version was published.
// Nothing is fake. These versions are years old and their dates do not move,
// so a failure means that pkgwhen no longer reads the registry's answer, or,
// with exit code 3, that the registry could not be asked twice in a row.
//
// GitHub is asked with GITHUB_TOKEN, GH_TOKEN, or gh's own token. With none
// of them it allows 60 requests an hour from one address; once those are
// spent, the GitHub case fails with exit code 3 and stderr says for how long.
func TestPublished(t *testing.T) {
	for _, tt := range []struct{ pkg, version, published string }{
		{"pypi:six", "1.16.0", "2021-05-05T14:18:17Z"},
		{"npm:left-pad", "1.3.0", "2018-04-09T01:10:45Z"},
		{"github-releases:cli/cli", "v2.0.0", "2021-08-24T12:05:24Z"},
	} {
		t.Run(tt.pkg, func(t *testing.T) {
			t.Parallel()
			arg := tt.pkg + "@" + tt.version
			r := runBin(t, arg)
			if r.exitCode == 3 {
				t.Logf("%s could not be asked, trying once more: %s", arg, r.stderr)
				r = runBin(t, arg)
			}
			// The age and the marks follow, and those can change.
			if r.exitCode != 0 || !strings.HasPrefix(r.stdout, tt.version+"  "+tt.published+"  ") || r.stderr != "" {
				t.Errorf("%s = %+v", arg, r)
			}
		})
	}
}

// TestList lists a package of each registry in one call, with the same old
// versions among the rows. The releases on GitHub take more than one page.
func TestList(t *testing.T) {
	args := []string{"--all", "pypi:six", "npm:left-pad", "github-releases:cli/cli"}
	r := runBin(t, args...)
	if r.exitCode == 3 {
		t.Logf("%v could not be asked, trying once more: %s", args, r.stderr)
		r = runBin(t, args...)
	}
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("%v = %+v", args, r)
	}
	var rows []string
	for line := range strings.Lines(r.stdout) {
		if cells := strings.Fields(line); len(cells) >= 3 {
			rows = append(rows, strings.Join(cells[:3], " "))
		}
	}
	for _, want := range []string{"pypi:six 1.16.0 2021-05-05", "npm:left-pad 1.3.0 2018-04-09", "github-releases:cli/cli v2.0.0 2021-08-24"} {
		if !slices.Contains(rows, want) {
			t.Errorf("%v has no row %q:\n%s", args, want, r.stdout)
		}
	}
}
