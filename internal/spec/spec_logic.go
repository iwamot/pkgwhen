// Package spec parses the REGISTRY:NAME[@VERSION] argument.
package spec

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// registries lists the accepted registry names, in help order.
var registries = []string{"pypi", "npm", "github-releases"}

// npmName is what the npm registry takes as a package name, as
// validate-npm-package-name has it for packages old and new. The registry
// answers some other names with another package or with an empty document.
var npmName = regexp.MustCompile(`^(@[A-Za-z0-9!~*'()._-]+/)?[A-Za-z0-9!~*'()-][A-Za-z0-9!~*'()._-]*$`)

// Spec is one parsed argument. Version is empty when no @VERSION was given.
type Spec struct {
	Registry string
	Name     string
	Version  string
}

// String renders the spec back in argument form, for messages.
func (s Spec) String() string {
	if s.Version == "" {
		return s.Registry + ":" + s.Name
	}
	return s.Registry + ":" + s.Name + "@" + s.Version
}

// Parse splits REGISTRY:NAME[@VERSION]. The version is cut at the last "@"
// that is not the first character of NAME, so npm scoped packages such as
// @types/node@22.0.0 keep their leading "@". npm names must be NAME or
// @SCOPE/NAME, and GitHub names OWNER/REPO.
func Parse(arg string) (Spec, error) {
	registry, rest, ok := strings.Cut(arg, ":")
	if !ok || registry == "" {
		return Spec{}, fmt.Errorf("%q: want REGISTRY:NAME[@VERSION], where REGISTRY is %s", arg, strings.Join(registries, ", "))
	}
	if !slices.Contains(registries, registry) {
		return Spec{}, fmt.Errorf("unknown registry %q: want %s", registry, strings.Join(registries, ", "))
	}
	s := Spec{Registry: registry, Name: rest}
	if at := strings.LastIndex(rest, "@"); at > 0 {
		s.Name, s.Version = rest[:at], rest[at+1:]
		if s.Version == "" {
			return Spec{}, fmt.Errorf("%q: nothing after @", arg)
		}
	}
	if wrong := nameProblem(s.Registry, s.Name); wrong != "" {
		return Spec{}, fmt.Errorf("%q: %s", arg, wrong)
	}
	return s, nil
}

// nameProblem words why registry has no package that could be called name, or
// is "" when it could have one.
func nameProblem(registry, name string) string {
	switch {
	case name == "":
		return fmt.Sprintf("no package name after the %s: prefix", registry)
	case registry == "npm" && !npmName.MatchString(name):
		return "not an npm package name; want NAME or @SCOPE/NAME"
	case registry == "github-releases" && !isOwnerAndRepo(name):
		return "github-releases wants OWNER/REPO"
	}
	return ""
}

// isOwnerAndRepo reports whether name is two parts with one "/" between them.
func isOwnerAndRepo(name string) bool {
	owner, repo, ok := strings.Cut(name, "/")
	return ok && owner != "" && repo != "" && !strings.Contains(repo, "/")
}
