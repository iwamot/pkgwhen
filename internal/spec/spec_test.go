package spec

import (
	"strings"
	"testing"
)

// Names each registry takes, and versions, which may hold anything but an
// @ and may be left out.
var (
	specNames = map[string][]string{
		"pypi":            {"openai-agents", "a", "a/b"},
		"npm":             {"fastq", "@types/node", "a.b-c_d"},
		"github-releases": {"aubepkg/aube", "a/b"},
	}
	specVersions = []string{"", "0.21.0", "v2.2.12", "1.0.0-beta.1", "latest", ":"}
)

func TestParseReadsBackWhatStringWrites(t *testing.T) {
	for registry, names := range specNames {
		for _, name := range names {
			for _, version := range specVersions {
				s := Spec{registry, name, version}
				got, err := Parse(s.String())
				if err != nil || got != s {
					t.Errorf("Parse(%q) = %#v, %v; want %#v", s.String(), got, err, s)
				}
			}
		}
	}
}

func TestParseRefusesWhatItCannotRead(t *testing.T) {
	cases := map[string]string{
		"openai-agents":  "want REGISTRY:NAME",
		"":               "want REGISTRY:NAME",
		":openai-agents": "want REGISTRY:NAME",
		"cargo:serde":    `unknown registry "cargo"`,
		"PyPI:requests":  `unknown registry "PyPI"`,
		"npm :fastq":     `unknown registry "npm "`,
		" pypi:requests": `unknown registry " pypi"`,
	}
	// Each registry, with nothing after the @ of a version, or no name.
	for registry := range specNames {
		cases[registry+":"] = "no package name"
		cases[registry+":a/b@"] = "nothing after @"
	}
	// A GitHub name is one owner and one repo, both there.
	for _, name := range []string{"aube", "/aube", "jdx/", "aubepkg/aube/extra", "/", "a//b"} {
		for _, version := range []string{"", "@v1"} {
			cases["github-releases:"+name+version] = "wants OWNER/REPO"
		}
	}
	for arg, want := range cases {
		if got, err := Parse(arg); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q) = %#v, %v; want an error containing %q", arg, got, err, want)
		}
	}
}

func TestString(t *testing.T) {
	if got := (Spec{"npm", "@types/node", ""}).String(); got != "npm:@types/node" {
		t.Errorf("String = %q", got)
	}
	if got := (Spec{"npm", "@types/node", "22.0.0"}).String(); got != "npm:@types/node@22.0.0" {
		t.Errorf("String = %q", got)
	}
}
