// Package lockfile defines the Ecosystem-agnostic domain model that a
// format-specific parser (composerlock, npmlock, pipreq, ...) produces and
// that dependencydiff consumes, so the diff logic never needs to know which
// Dependency File format (see CONTEXT.md) a Lock was read from.
//
// The package predates the Requirements File (see CONTEXT.md), so its name
// says Lockfile where the domain now says Dependency File. Renaming it would
// not buy enough to be worth the churn: the type it defines, Lock, is the same
// shape either way.
package lockfile

import (
	"fmt"
	"strings"
)

// Ecosystem identifies which (language, package manager) pairing a Lock was
// parsed from (see CONTEXT.md).
type Ecosystem int

const (
	Composer Ecosystem = iota
	NPM
	Pip
	Pnpm
	Uv
	Yarn
)

// knownEcosystems lists every Ecosystem the bot can actually read, in a
// stable order. It backs both token validation (ParseEcosystem) and the error
// message listing the accepted tokens.
//
// The order is alphabetical, which is also the order Ecosystem sections appear
// in a Dependency Report.
var knownEcosystems = []Ecosystem{Composer, NPM, Pip, Pnpm, Uv, Yarn}

// String returns the human-readable Ecosystem name, used as the section
// heading in the Bot Comment and as the canonical command-line token (matched
// case-insensitively by ParseEcosystem).
func (e Ecosystem) String() string {
	switch e {
	case NPM:
		return "npm"
	case Pip:
		return "pip"
	case Pnpm:
		return "pnpm"
	case Uv:
		return "uv"
	case Yarn:
		return "Yarn"
	default:
		return "Composer"
	}
}

// VersionScheme identifies the ordering rules an Ecosystem's version labels
// follow (see CONTEXT.md: Version Scheme), so the diff can pick a comparator
// that matches the specification the labels were actually written against
// rather than trying each in turn.
type VersionScheme int

const (
	// SchemeSemVer is Semantic Versioning, the scheme of every Ecosystem
	// whose Dependency File is a Lockfile, except uv.
	SchemeSemVer VersionScheme = iota
	// SchemePEP440 is PEP 440, the scheme of Python's Ecosystems.
	SchemePEP440
)

// VersionScheme returns the Version Scheme e's version labels follow. Naming
// it on the Ecosystem, rather than switching on the Ecosystem where a
// comparison happens, is what makes a future Python Ecosystem (poetry, pdm)
// declare PEP 440 by construction instead of by remembering to extend a
// switch elsewhere.
func (e Ecosystem) VersionScheme() VersionScheme {
	if e == Pip || e == Uv {
		return SchemePEP440
	}

	return SchemeSemVer
}

// ParseEcosystem resolves a case-insensitive token (e.g. "composer", "PNPM")
// to its Ecosystem, or returns an error naming the accepted tokens. Only
// Ecosystems the bot can actually read are accepted (see knownEcosystems).
func ParseEcosystem(s string) (Ecosystem, error) {
	for _, e := range knownEcosystems {
		if strings.EqualFold(s, e.String()) {
			return e, nil
		}
	}
	return 0, fmt.Errorf("unknown ecosystem %q (known: %s)", s, strings.Join(ecosystemTokens(), ", "))
}

// ecosystemTokens returns the accepted command-line tokens (lowercased Ecosystem
// names), in knownEcosystems order, for use in validation error messages.
func ecosystemTokens() []string {
	tokens := make([]string, len(knownEcosystems))
	for i, e := range knownEcosystems {
		tokens[i] = strings.ToLower(e.String())
	}
	return tokens
}

// EcosystemSet is a set of Ecosystems, used to represent the Considered
// Ecosystems (see CONTEXT.md) an operator restricts a run to. It is a bitmask
// so it stays a comparable value (Config embeds it and is compared with ==).
// The zero value is the empty set.
type EcosystemSet uint

// With returns s with e added.
func (s EcosystemSet) With(e Ecosystem) EcosystemSet {
	return s | 1<<uint(e)
}

// Contains reports whether e is a member of s.
func (s EcosystemSet) Contains(e Ecosystem) bool {
	return s&(1<<uint(e)) != 0
}

// IsEmpty reports whether s has no members.
func (s EcosystemSet) IsEmpty() bool {
	return s == 0
}

// Package is a single dependency entry from a Lock.
type Package struct {
	Name      string
	Version   string
	Reference string // resolved commit/identifier behind Version, when it can differ independently of Version (see CONTEXT.md: Reference Change); empty when not applicable
	SourceURL string // best-effort browsable canonical page for the package - its repository where the Dependency File names one, otherwise the registry's project page; empty when neither is available
}

// Lock is the parsed content of one Ecosystem's Dependency File (see
// CONTEXT.md): a Lockfile for most Ecosystems, a Requirements File for pip.
type Lock struct {
	// Combined is true when the Dependency File doesn't distinguish production
	// from development dependencies at all (see CONTEXT.md: Production
	// dependencies / Development dependencies) — e.g. pnpm lockfileVersion
	// 9.0, which dropped the per-package "dev" flag lockfileVersion 5.x and
	// 6.0 had. When true, Packages holds every dependency and PackagesDev
	// is unused.
	Combined    bool
	Packages    []Package // production dependencies, or every dependency when Combined is true
	PackagesDev []Package // development dependencies; always empty when Combined is true
}
