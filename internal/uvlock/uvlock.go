// Package uvlock parses the TOML content of a uv.lock file into the generic
// lockfile.Lock domain type.
//
// uv.lock is a true Lockfile (see CONTEXT.md), the first Python one: unlike
// requirements.txt and pyproject.toml, it names a fully resolved, transitive
// dependency graph. It records no per-package production/development flag
// the way npm's or Composer's Lockfiles do, but the graph itself carries the
// same information implicitly: the uv Ecosystem's Production/Development
// split is computed by walking it (see reachable), rather than read off a
// field.
package uvlock

import (
	"fmt"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
	"github.com/jdecool/dependency-diff-notes/internal/pep440"
)

// supportedVersion is the only uv.lock "version" this parser understands.
// uv.lock also carries a "revision" field, tracking backwards-compatible
// refinements within a version (it has moved 1 -> 2 -> 3 without changing
// anything this parser reads) - only "version" is gated, the same way
// pnpmlock gates on lockfileVersion's major shape rather than every point
// release.
const supportedVersion = 1

// rawLock is the document root of uv.lock.
type rawLock struct {
	Version  int          `toml:"version"`
	Packages []rawPackage `toml:"package"`
}

// rawPackage is one "[[package]]" entry: a single resolved node in the
// dependency graph, which may be one of several forks of the same Name (see
// node, foldVersions) when uv's resolver picked different versions for
// different Python versions or platforms.
type rawPackage struct {
	Name    string    `toml:"name"`
	Version string    `toml:"version"`
	Source  rawSource `toml:"source"`

	// Dependencies are this package's own production dependency edges.
	Dependencies []rawEdge `toml:"dependencies"`

	// OptionalDependencies holds this package's extras (PEP 621
	// [project.optional-dependencies]), keyed by extra name. An edge into
	// this package only follows one of these groups when the edge itself
	// names that extra (see rawEdge.Extra) - an extra nobody requests is
	// never walked, the same treatment pip's pyproject.toml Requirements
	// Format gives extras (see docs/adr/0011-pyproject-toml-requirements-format.md).
	OptionalDependencies map[string][]rawEdge `toml:"optional-dependencies"`

	// DevDependencies holds this package's development dependency groups
	// (uv's own dev-dependencies convention or PEP 735 dependency-groups -
	// uv.lock normalizes either source into this same shape), keyed by group
	// name. Every group is a Development root: there is no standard single
	// group name to single out as canonical, the same reasoning pip's
	// pyproject.toml Requirements Format applies to [dependency-groups].
	DevDependencies map[string][]rawEdge `toml:"dev-dependencies"`
}

// rawSource is a "[[package]] source" table. Exactly one field is set: which
// one identifies the kind of source (see classify).
type rawSource struct {
	Registry  string `toml:"registry"`
	Git       string `toml:"git"`
	URL       string `toml:"url"`
	Editable  string `toml:"editable"`
	Virtual   string `toml:"virtual"`
	Directory string `toml:"directory"`
}

// rawEdge is one entry of a dependencies/optional-dependencies/dev-dependencies
// array: a reference to another package by name, naming the extras (if any)
// requested of it. uv.lock also carries the edge's resolved version, source
// and marker, none of which this parser reads - the target rawPackage's own
// fields already carry its resolved version, and every fork of a name is
// folded into one row regardless of marker (see node, foldVersions).
type rawEdge struct {
	Name  string   `toml:"name"`
	Extra []string `toml:"extra"`
}

// sourceKind classifies a rawSource (see classify).
type sourceKind int

const (
	// sourceUnreported covers every source kind this parser does not report
	// as a Dependency Change: a virtual or editable local project (the
	// repository's own code - the root project or a workspace member) or a
	// non-editable local directory dependency. Its version moves when the
	// author edits it, not when a dependency changes, and that change is
	// already visible in the Change Request's own diff - the same reasoning
	// npmlock's Link skip and pipreq's "-e ." skip apply. It also covers a
	// source table this parser does not recognize at all (defensive: a
	// future uv.lock revision may add a source kind this parser predates;
	// silently not reporting it is preferable to failing the run over a
	// revision uv itself calls backwards-compatible).
	//
	// A package of this kind is still walked (its own Dependencies are
	// expanded) - only whether it is reported as a row is affected.
	sourceUnreported sourceKind = iota
	sourceRegistry
	sourceGit
	sourceDirectURL
)

// classify reports which kind of source s is, and the URL naming it
// (the registry's base URL, or the git/direct-download URL) for the kinds
// that carry one.
func (s rawSource) classify() (sourceKind, string) {
	switch {
	case s.Registry != "":
		return sourceRegistry, s.Registry
	case s.Git != "":
		return sourceGit, s.Git
	case s.URL != "":
		return sourceDirectURL, s.URL
	default:
		return sourceUnreported, ""
	}
}

// node is one package name's graph node: every rawPackage fork sharing that
// Name folded together (see foldVersions), plus its outgoing edges.
type node struct {
	kind       sourceKind
	sourceURL  string   // meaningful only when kind != sourceUnreported
	versions   []string // one per fork, in file order
	references []string // git commit per fork that has one, in file order

	dependencies         []rawEdge
	optionalDependencies map[string][]rawEdge
	devDependencies      []rawEdge // every group already flattened together
}

// Parse parses the raw TOML content of a uv.lock file.
func Parse(data []byte) (lockfile.Lock, error) {
	var raw rawLock
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return lockfile.Lock{}, fmt.Errorf("decode uv.lock: %w", err)
	}

	if raw.Version != supportedVersion {
		return lockfile.Lock{}, fmt.Errorf("parse uv.lock: unsupported version %d (supported: %d)", raw.Version, supportedVersion)
	}

	graph := buildGraph(raw.Packages)

	production := reachable(graph, productionRoots(graph))
	development := reachable(graph, developmentRoots(graph))
	for name := range production {
		delete(development, name) // Production wins a package reachable from both roots.
	}

	return lockfile.Lock{
		Packages:    buildPackages(graph, production),
		PackagesDev: buildPackages(graph, development),
	}, nil
}

// buildGraph indexes raw's packages by Name, folding every fork of a name
// (see node) into one node whose edges are the union of its forks' edges -
// forks disagree on which version was resolved for which Python version or
// platform, not on what that version itself depends on.
func buildGraph(packages []rawPackage) map[string]*node {
	graph := make(map[string]*node)

	for _, p := range packages {
		n, ok := graph[p.Name]
		if !ok {
			n = &node{optionalDependencies: make(map[string][]rawEdge)}
			graph[p.Name] = n
		}

		if n.kind == sourceUnreported {
			// The first fork determines the node's source; every fork of a
			// name is expected to share the same one.
			if kind, url := p.Source.classify(); kind != sourceUnreported {
				n.kind, n.sourceURL = kind, url
			}
		}

		if p.Version != "" {
			n.versions = append(n.versions, p.Version)
		}
		if n.kind == sourceGit {
			if ref := gitReference(p.Source.Git); ref != "" {
				n.references = append(n.references, ref)
			}
		}

		n.dependencies = append(n.dependencies, p.Dependencies...)
		for extra, edges := range p.OptionalDependencies {
			n.optionalDependencies[extra] = append(n.optionalDependencies[extra], edges...)
		}
		for _, edges := range p.DevDependencies {
			n.devDependencies = append(n.devDependencies, edges...)
		}
	}

	return graph
}

// productionRoots returns the dependency edges of every local package in
// graph (the repository's own code: the root project, and every workspace
// member) - the starting points of the Production reachability walk. A
// project with no workspace has exactly one local package, so this reduces
// to "the root project's own dependencies" in the common case; a workspace
// with several members contributes each member's own dependencies too, which
// is what still reaches a member's third-party dependencies when nothing
// else in the graph names that member (see docs/adr/0013-uv-lockfile-ecosystem.md).
func productionRoots(graph map[string]*node) []rawEdge {
	var roots []rawEdge
	for _, n := range graph {
		if n.kind == sourceUnreported {
			roots = append(roots, n.dependencies...)
		}
	}
	return roots
}

// developmentRoots returns the development dependency edges of every local
// package in graph, the Development counterpart of productionRoots.
func developmentRoots(graph map[string]*node) []rawEdge {
	var roots []rawEdge
	for _, n := range graph {
		if n.kind == sourceUnreported {
			roots = append(roots, n.devDependencies...)
		}
	}
	return roots
}

// reachable returns the set of package names reachable from roots: each
// root's own name, every name reachable through its dependencies, and -
// only for the extras a traversed edge actually names - the packages an
// optional-dependencies group adds. A name is visited at most once, so a
// dependency cycle does not loop forever.
func reachable(graph map[string]*node, roots []rawEdge) map[string]bool {
	visited := make(map[string]bool)
	queue := append([]rawEdge(nil), roots...)

	for len(queue) > 0 {
		edge := queue[0]
		queue = queue[1:]

		if visited[edge.Name] {
			continue
		}
		visited[edge.Name] = true

		n, ok := graph[edge.Name]
		if !ok {
			continue // A dangling edge - not expected in a well-formed lock.
		}

		queue = append(queue, n.dependencies...)
		for _, extra := range edge.Extra {
			queue = append(queue, n.optionalDependencies[extra]...)
		}
	}

	return visited
}

// buildPackages renders names into the reported Packages of a Lock: every
// name whose node is a reported source kind (see sourceKind), sorted
// alphabetically. A local package's own name is silently dropped even though
// it was walked, per sourceUnreported.
func buildPackages(graph map[string]*node, names map[string]bool) []lockfile.Package {
	var out []lockfile.Package

	for name := range names {
		n := graph[name]
		if n.kind == sourceUnreported {
			continue
		}

		out = append(out, lockfile.Package{
			Name:      name,
			Version:   foldVersions(n.versions),
			Reference: foldVersions(n.references),
			SourceURL: sourceURL(name, n),
		})
	}

	sortByName(out)

	return out
}

// sourceURL returns the best-effort browsable link for a reported node: the
// PyPI project page for a registry package, the repository URL for a git
// package, or "" for a direct URL dependency (a link straight to a wheel or
// sdist is not a browsable page, and this project's stance - see pipreq - is
// that no link beats a broken one).
func sourceURL(name string, n *node) string {
	switch n.kind {
	case sourceRegistry:
		return pypiURL(name)
	case sourceGit:
		return repositoryURL(n.sourceURL)
	default:
		return ""
	}
}

// pypiURL returns the canonical PyPI project page for a normalized package
// name. Restated from pipreq's identical helper rather than shared: uv.lock
// arrives already PEP 503 normalized, so nothing else here needs pipreq at
// all (see docs/adr/0013-uv-lockfile-ecosystem.md).
func pypiURL(name string) string {
	return "https://pypi.org/project/" + name + "/"
}

// gitReference extracts the resolved commit uv appends to a git source URL
// after "#", e.g.
// "https://github.com/pypa/packaging.git?branch=main#b62954b62d04f58a939d2856c67ebe4de32cdb5d".
func gitReference(url string) string {
	i := strings.LastIndex(url, "#")
	if i == -1 {
		return ""
	}
	return url[i+1:]
}

// repositoryURL turns a uv.lock git source URL into a browsable repository
// URL: uv's own query (branch=/tag=/rev=) and the resolved-commit fragment
// are stripped, along with a trailing ".git".
func repositoryURL(gitURL string) string {
	if i := strings.IndexAny(gitURL, "?#"); i != -1 {
		gitURL = gitURL[:i]
	}
	return strings.TrimSuffix(gitURL, ".git")
}

// foldVersions folds every fork's value (a Version or a Reference) into the
// single string a Package reports: deduplicated, and ordered by PEP 440 when
// every value parses as one, falling back to a lexical order (still
// deterministic) when a value doesn't - references are commit hashes, never
// versions, so they always take the lexical path. A single value is
// returned bare, so the common case (a name uv did not fork) keeps a plain,
// directly comparable version and gets Change Direction as normal; two or
// more are comma-joined, which is not itself a valid version under any
// scheme and therefore reports no Direction (see CONTEXT.md: Change
// Direction) - a fork is an undifferentiated change, not an upgrade or
// downgrade.
func foldVersions(values []string) string {
	seen := make(map[string]bool, len(values))
	var unique []string

	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		unique = append(unique, v)
	}

	sort.Slice(unique, func(i, j int) bool {
		if cmp, ok := pep440.Compare(unique[i], unique[j]); ok {
			return cmp < 0
		}
		return unique[i] < unique[j]
	})

	return strings.Join(unique, ", ")
}

// sortByName sorts packages alphabetically by Name, in place.
func sortByName(packages []lockfile.Package) {
	sort.Slice(packages, func(i, j int) bool {
		return packages[i].Name < packages[j].Name
	})
}
