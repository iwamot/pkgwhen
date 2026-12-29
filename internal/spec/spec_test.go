package spec

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// pieces of a name, put together in every way: letters, and the characters
// that separate the parts of an argument.
var namePieces = []string{"a", "/", "@", ":", "b-1.0"}

// names are every string of up to four pieces, and names as registries have
// them.
func names() []string {
	out := []string{
		"", "openai-agents", "@types/node", "aubepkg/aube", "aubepkg/aube/extra", "a.b-c_d",
		".", "..", ".a", "_a", "-", "JSONStream", "a~!*'()", "@a_b.c/d", "@a/.b", "@a/_b", "@a/b/", "a%2Fb", "a b", " a", "a?b", "a#b", "é",
	}
	frontier := []string{""}
	for range 4 {
		var next []string
		for _, s := range frontier {
			for _, piece := range namePieces {
				next = append(next, s+piece)
			}
		}
		out = append(out, next...)
		frontier = next
	}
	return out
}

var versions = []string{"", "0.21.0", "v2.2.12", "1.0.0-beta.1", "latest", ":", "a/b"}

// takes reports whether registry can have a package called name: any for
// PyPI, one owner and one repository for GitHub, and for npm a name, or a
// scope and a name, that a URL holds without escaping and where the name
// starts with neither "." nor "_".
func takes(registry, name string) bool {
	parts := strings.Split(name, "/")
	switch registry {
	case "github-releases":
		return len(parts) == 2 && !slices.Contains(parts, "")
	case "npm":
		if scope, scoped := strings.CutPrefix(parts[0], "@"); scoped {
			parts[0] = scope
			if len(parts) != 2 {
				return false
			}
		} else if len(parts) != 1 {
			return false
		}
		last := parts[len(parts)-1]
		return !slices.Contains(parts, "") &&
			!strings.ContainsAny(strings.Join(parts, ""), "@: %?#é") &&
			!strings.HasPrefix(last, ".") && !strings.HasPrefix(last, "_")
	default:
		return name != ""
	}
}

// refusal is what an argument whose name registry cannot have is told.
var refusal = map[string]string{
	"npm":             "not an npm package name; want NAME or @SCOPE/NAME",
	"github-releases": "github-releases wants OWNER/REPO",
}

// eachSpec calls check with every registry, name it can have, and version,
// and the argument they are written as.
func eachSpec(check func(s Spec, arg string)) {
	for _, registry := range []string{"pypi", "npm", "github-releases"} {
		for _, name := range names() {
			for _, version := range versions {
				arg := registry + ":" + name
				if version != "" {
					arg += "@" + version
				}
				if takes(registry, name) {
					check(Spec{registry, name, version}, arg)
				}
			}
		}
	}
}

func TestStringWritesTheArgument(t *testing.T) {
	eachSpec(func(s Spec, arg string) {
		if got := s.String(); got != arg {
			t.Fatalf("%#v.String() = %q, want %q", s, got, arg)
		}
	})
}

// An argument is read as the parts it is written from. A name with an "@"
// past its first character is left out where there is no version, since its
// end reads as one.
func TestParseReadsThePartsOfAnArgument(t *testing.T) {
	eachSpec(func(s Spec, arg string) {
		if s.Version == "" && strings.LastIndex(s.Name, "@") > 0 {
			return
		}
		if got, err := Parse(arg); err != nil || got != s {
			t.Fatalf("Parse(%q) = %#v, %v; want %#v", arg, got, err, s)
		}
	})
}

// An argument that is refused says which of its parts is wrong, the first one
// first: no registry, one there is not, nothing where the version should be,
// no name, or a name the registry cannot have.
func TestParseNamesThePartThatIsWrong(t *testing.T) {
	const known = "pypi, npm, github-releases"
	for _, registry := range []string{"", "pypi", "npm", "github-releases", "cargo", "PyPI", "npm ", " pypi"} {
		for _, name := range names() {
			for _, end := range []string{"", "@", "@v1"} {
				arg := registry + ":" + name + end
				ends := strings.HasSuffix(name+end, "@") && len(name+end) > 1
				given := name
				if i := strings.LastIndex(name, "@"); end == "" && i > 0 {
					given = name[:i]
				}
				if name == "" {
					// An "@" with no name before it is part of the name.
					given = end
				}
				want := ""
				switch {
				case registry == "":
					want = fmt.Sprintf("%q: want REGISTRY:NAME[@VERSION], where REGISTRY is %s", arg, known)
				case !slices.Contains(strings.Split(known, ", "), registry):
					want = fmt.Sprintf("unknown registry %q: want %s", registry, known)
				case ends:
					want = fmt.Sprintf("%q: nothing after @", arg)
				case given == "":
					want = fmt.Sprintf("%q: no package name after the %s: prefix", arg, registry)
				case !takes(registry, given):
					want = fmt.Sprintf("%q: %s", arg, refusal[registry])
				}
				got, err := Parse(arg)
				if want == "" {
					if err != nil {
						t.Fatalf("Parse(%q) err = %v", arg, err)
					}
				} else if err == nil || err.Error() != want || got != (Spec{}) {
					t.Fatalf("Parse(%q) = %#v, %v; want %q", arg, got, err, want)
				}
			}
		}
	}
	// Without a colon there is no registry.
	for _, arg := range []string{"", "openai-agents", "pypi", "@types/node", "a/b@1"} {
		if got, err := Parse(arg); err == nil || !strings.HasPrefix(err.Error(), fmt.Sprintf("%q: want REGISTRY:NAME", arg)) || got != (Spec{}) {
			t.Errorf("Parse(%q) = %#v, %v", arg, got, err)
		}
	}
}
