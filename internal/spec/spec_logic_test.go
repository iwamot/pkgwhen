package spec

import "testing"

func TestString(t *testing.T) {
	for _, tt := range []struct {
		spec Spec
		want string
	}{
		{Spec{"pypi", "openai-agents", ""}, "pypi:openai-agents"},
		{Spec{"npm", "@types/node", "22.0.0"}, "npm:@types/node@22.0.0"},
		{Spec{"github-releases", "aubepkg/aube", "v2.2.12"}, "github-releases:aubepkg/aube@v2.2.12"},
		{Spec{}, ":"},
	} {
		if got := tt.spec.String(); got != tt.want {
			t.Errorf("%#v.String() = %q, want %q", tt.spec, got, tt.want)
		}
	}
}

func TestParse(t *testing.T) {
	for _, tt := range []struct {
		arg  string
		want Spec
	}{
		{"pypi:openai-agents", Spec{"pypi", "openai-agents", ""}},
		{"pypi:openai-agents@0.21.0", Spec{"pypi", "openai-agents", "0.21.0"}},
		{"npm:typescript", Spec{"npm", "typescript", ""}},
		{"npm:@types/node", Spec{"npm", "@types/node", ""}},
		{"npm:@types/node@22.0.0", Spec{"npm", "@types/node", "22.0.0"}},
		{"github-releases:aubepkg/aube", Spec{"github-releases", "aubepkg/aube", ""}},
		{"github-releases:aubepkg/aube@v2.2.12", Spec{"github-releases", "aubepkg/aube", "v2.2.12"}},
		// The version is after the last "@", and can hold what a name cannot.
		{"github-releases:o/r@release/1.0:x", Spec{"github-releases", "o/r", "release/1.0:x"}},
		{"pypi:a@b@1.0", Spec{"pypi", "a@b", "1.0"}},
		{"pypi:@a", Spec{"pypi", "@a", ""}},
		{"pypi:a:b", Spec{"pypi", "a:b", ""}},
	} {
		if got, err := Parse(tt.arg); err != nil || got != tt.want {
			t.Errorf("Parse(%q) = %#v, %v; want %#v", tt.arg, got, err, tt.want)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, tt := range []struct{ arg, want string }{
		// No registry, or one there is not.
		{"", `"": want REGISTRY:NAME[@VERSION], where REGISTRY is pypi, npm, github-releases`},
		{"openai-agents", `"openai-agents": want REGISTRY:NAME[@VERSION], where REGISTRY is pypi, npm, github-releases`},
		{"pypi", `"pypi": want REGISTRY:NAME[@VERSION], where REGISTRY is pypi, npm, github-releases`},
		{":six", `":six": want REGISTRY:NAME[@VERSION], where REGISTRY is pypi, npm, github-releases`},
		{"cargo:serde", `unknown registry "cargo": want pypi, npm, github-releases`},
		{"PyPI:six", `unknown registry "PyPI": want pypi, npm, github-releases`},
		{" npm:six", `unknown registry " npm": want pypi, npm, github-releases`},
		// No version after the "@".
		{"pypi:six@", `"pypi:six@": nothing after @`},
		{"npm:@types/node@", `"npm:@types/node@": nothing after @`},
		{"npm:@@", `"npm:@@": nothing after @`},
		// A name the registry cannot have.
		{"pypi:", `"pypi:": no package name after the pypi: prefix`},
		{"npm:@22.0.0", `"npm:@22.0.0": not an npm package name; want NAME or @SCOPE/NAME`},
		{"npm:react/dom@1", `"npm:react/dom@1": not an npm package name; want NAME or @SCOPE/NAME`},
		{"github-releases:aube@1", `"github-releases:aube@1": github-releases wants OWNER/REPO`},
	} {
		if got, err := Parse(tt.arg); got != (Spec{}) || err == nil || err.Error() != tt.want {
			t.Errorf("Parse(%q) = %#v, %v; want %q", tt.arg, got, err, tt.want)
		}
	}
}

func TestNameProblem(t *testing.T) {
	for _, tt := range []struct{ registry, name, want string }{
		{"pypi", "openai-agents", ""},
		{"pypi", "a/b c", ""},
		{"pypi", "", "no package name after the pypi: prefix"},
		{"npm", "", "no package name after the npm: prefix"},
		{"github-releases", "", "no package name after the github-releases: prefix"},
		// What validate-npm-package-name takes for a new package or an old one.
		{"npm", "some-package", ""},
		{"npm", "example.com", ""},
		{"npm", "under_score", ""},
		{"npm", "123numeric", ""},
		{"npm", "@npm/thingy", ""},
		{"npm", "@npm-zors/money!time.js", ""},
		{"npm", "@a_b.c/d", ""},
		{"npm", "JSONStream", ""},
		{"npm", "crazy!", ""},
		{"npm", "a~!*'()", ""},
		// And what it refuses.
		{"npm", ".start-with-period", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "_start-with-underscore", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "@npm/.package", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "@npm/_package", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "contain:colons", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", " leading-space", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "trailing-space ", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "s/l/a/s/h/e/s", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "@npm", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "@/node", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "@npm/", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "@npm/a/b", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "a%2Fb", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "a?b", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "a#b", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "é", "not an npm package name; want NAME or @SCOPE/NAME"},
		{"npm", "a\n", "not an npm package name; want NAME or @SCOPE/NAME"},
		// It refuses this one too, but the registry has it.
		{"npm", "-", ""},
		{"github-releases", "aubepkg/aube", ""},
		{"github-releases", "aube", "github-releases wants OWNER/REPO"},
	} {
		if got := nameProblem(tt.registry, tt.name); got != tt.want {
			t.Errorf("nameProblem(%q, %q) = %q, want %q", tt.registry, tt.name, got, tt.want)
		}
	}
}

func TestIsOwnerAndRepo(t *testing.T) {
	for _, tt := range []struct {
		name string
		want bool
	}{
		{"cli/cli", true},
		{"a/.github", true},
		{"cli", false},
		{"/cli", false},
		{"cli/", false},
		{"/", false},
		{"", false},
		{"cli/cli/", false},
		{"cli/cli/releases", false},
		{"cli//cli", false},
	} {
		if got := isOwnerAndRepo(tt.name); got != tt.want {
			t.Errorf("isOwnerAndRepo(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
