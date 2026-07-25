// Package pep440 compares two version labels as they appear verbatim in a
// Requirements File, so a Dependency Change of type Updated can be reported as
// an upgrade or a downgrade rather than an undifferentiated change (see
// CONTEXT.md).
//
// It is the PEP 440 counterpart of the semver package: pip's Version Scheme
// (see CONTEXT.md) is PEP 440, not Semantic Versioning, and the two disagree on
// shapes that are ordinary in Python - pre-releases spelled "1.0rc1" rather
// than "1.0.0-rc.1", post- and dev-releases ("1.0.post1", "1.0.dev0"), epochs
// ("1!2.0"), and release segments of any length ("1.0.0.1").
//
// It is a thin adaptation layer over github.com/aquasecurity/go-pep440-version
// (see docs/adr/0010-pep440-comparison-dependency.md), and exists as its own
// package for the same two reasons semver does: it converts "not a version at
// all" into an explicit boolean, and it keeps the third-party package behind a
// seam this project controls.
package pep440

import (
	pep440 "github.com/aquasecurity/go-pep440-version"
)

// Compare compares two version labels. It returns -1 if a sorts before b, 0 if
// they are equal, and +1 if a sorts after b.
//
// The boolean reports whether the comparison is meaningful at all: it is false
// when either label is not a PEP 440 version, in which case the int is 0 and
// must be ignored. That is the common case for a Requirements File, whose
// Version holds the specifier verbatim whenever it is not an exact "==" pin
// (see CONTEXT.md: Requirements File) - ">=4.0,<5", "~=2.31.0", a git URL, and
// the empty label of an unconstrained requirement are all unorderable, and
// callers are expected to report an undifferentiated change rather than
// inventing a direction.
//
// Comparison follows PEP 440 as implemented by the underlying package: the
// epoch dominates, release segments compare element-wise with missing trailing
// segments treated as zero (so "1.0" equals "1.0.0"), a pre-release sorts
// before the release it precedes, a post-release after it, and a dev-release
// before everything else at the same level.
func Compare(a, b string) (int, bool) {
	va, err := pep440.Parse(a)
	if err != nil {
		return 0, false
	}

	vb, err := pep440.Parse(b)
	if err != nil {
		return 0, false
	}

	return va.Compare(vb), true
}
