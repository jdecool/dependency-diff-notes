package pipreq

import (
	"fmt"
	"slices"
	"sort"

	"github.com/BurntSushi/toml"

	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
)

// pyprojectFile is the subset of pyproject.toml this package reads: PEP 621's
// [project.dependencies] (see CONTEXT.md: Requirements Format) and PEP 735's
// [dependency-groups]. Everything else in the file - build-system config,
// [project.optional-dependencies], any [tool.*] table - is ignored: extras
// are conditionally installed rather than dependencies of the project itself,
// and a proprietary [tool.*] section belongs to whichever tool defines it,
// not to pip (see docs/adr/0011-pyproject-toml-requirements-format.md).
type pyprojectFile struct {
	Project struct {
		Dependencies []string `toml:"dependencies"`
		// Dynamic lists the [project] keys whose value is computed by the
		// build backend rather than written in the file. When it contains
		// "dependencies", [project.dependencies] is legitimately absent -
		// PEP 621 sanctions this - and there is nothing here to read.
		Dynamic []string `toml:"dynamic"`
	} `toml:"project"`
	// DependencyGroups holds PEP 735's [dependency-groups] table: each key
	// names a group, and each entry in its array is either a requirement
	// string or an inline table {include-group = "<name>"} referencing
	// another group. Decoding into []any is what lets one array hold both
	// shapes; flattenDependencyGroups tells them apart.
	DependencyGroups map[string][]any `toml:"dependency-groups"`
}

// ParsePyproject parses the content of a pyproject.toml file into a Lock:
// PEP 621's [project.dependencies] as Packages (Production), and PEP 735's
// [dependency-groups] - every group flattened into one bucket, since the PEP
// names no single group as canonically "the" development one - as
// PackagesDev (Development). Combined is always false: unlike requirements.txt,
// pyproject.toml can and does supply its own Production/Development split
// (see CONTEXT.md: Requirements Format and Production dependencies /
// Development dependencies).
//
// Unlike Parse, the error can be non-nil: pyproject.toml is a structured
// TOML document, not a line-oriented format with nothing to be malformed
// (see docs/adr/0009-pip-requirements-as-declared-constraints.md), so a
// truncated or invalid document, or a [dependency-groups] cycle or dangling
// include-group reference, is a hard failure rather than something to skip
// past.
func ParsePyproject(data []byte) (lockfile.Lock, error) {
	var file pyprojectFile
	if _, err := toml.Decode(string(data), &file); err != nil {
		return lockfile.Lock{}, fmt.Errorf("decode pyproject.toml: %w", err)
	}

	if slices.Contains(file.Project.Dynamic, "dependencies") {
		return lockfile.Lock{}, nil
	}

	var lock lockfile.Lock

	for _, requirement := range file.Project.Dependencies {
		if pkg, ok := parseRequirement(requirement); ok {
			lock.Packages = append(lock.Packages, pkg)
		}
	}
	sortByName(lock.Packages)

	dev, err := flattenDependencyGroups(file.DependencyGroups)
	if err != nil {
		return lockfile.Lock{}, err
	}

	for _, requirement := range dev {
		if pkg, ok := parseRequirement(requirement); ok {
			lock.PackagesDev = append(lock.PackagesDev, pkg)
		}
	}
	sortByName(lock.PackagesDev)

	return lock, nil
}

// flattenDependencyGroups resolves every group in groups (PEP 735's
// [dependency-groups]) into one flat list of requirement strings, following
// "include-group" references transitively so a composed group (e.g.
// dev = [{include-group = "test"}, {include-group = "docs"}, "black"]) loses
// none of its members. A group is visited at most once, so a diamond of
// includes does not duplicate the requirements it shares; a genuine cycle,
// or an include-group naming a group that doesn't exist, is an error rather
// than something to silently drop or loop forever on.
func flattenDependencyGroups(groups map[string][]any) ([]string, error) {
	var out []string
	visited := map[string]bool{}

	var visit func(name string, stack []string) error
	visit = func(name string, stack []string) error {
		if slices.Contains(stack, name) {
			return fmt.Errorf("dependency-groups: cycle detected: %s -> %s", joinPath(stack), name)
		}
		if visited[name] {
			return nil
		}

		entries, ok := groups[name]
		if !ok {
			return fmt.Errorf("dependency-groups: group %q not found (included from %s)", name, joinPath(stack))
		}

		visited[name] = true
		stack = append(stack, name)

		for _, entry := range entries {
			switch v := entry.(type) {
			case string:
				out = append(out, v)
			case map[string]any:
				if include, ok := v["include-group"].(string); ok {
					if err := visit(include, stack); err != nil {
						return err
					}
				}
			}
		}

		return nil
	}

	// Groups are visited in a stable order so a document with no cycles
	// produces the same flattened order on every run.
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if err := visit(name, nil); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// joinPath renders an include-group stack for an error message, e.g.
// "dev -> test". An empty stack (a top-level group) renders as "<root>".
func joinPath(stack []string) string {
	if len(stack) == 0 {
		return "<root>"
	}

	path := stack[0]
	for _, name := range stack[1:] {
		path += " -> " + name
	}

	return path
}
