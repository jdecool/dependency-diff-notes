// Package pipreq parses the content of a pip requirements file
// (requirements.txt) into the generic lockfile.Lock domain type.
//
// A requirements file is a Requirements File, not a Lockfile (see CONTEXT.md):
// it records the constraints a project declares, not the versions those
// constraints resolved to. Only an exact "==" pin names a single version; a
// range, a compatible-release operator, or a bare package name does not. Rather
// than guess at a resolution it cannot see, Parse keeps whatever the file
// actually says and lets the rest of the bot report an undifferentiated change
// wherever it isn't a version - the same treatment Composer's dev-* aliases and
// pnpm's workspace:* already get (see docs/adr/0009-pip-requirements-as-declared-constraints.md).
package pipreq

import (
	"regexp"
	"sort"
	"strings"

	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
)

// Parse parses the content of a pip requirements file into a Lock holding
// every requirement in Packages, with Combined set: one file on its own never
// distinguishes production from development dependencies. Composing a
// production and a development file into the two-group form is the caller's
// job, because a file cannot tell which of the two roles it is being read for.
//
// The error is always nil. A requirements file is a line-oriented format with
// no document structure to be malformed, so there is nothing a file can be that
// makes the whole of it unreadable the way a truncated JSON or YAML Lockfile
// can be; a line the parser cannot make sense of is skipped. The signature
// keeps the error so every Ecosystem's parser stays interchangeable.
func Parse(data []byte) (lockfile.Lock, error) {
	lock := lockfile.Lock{Combined: true}

	for _, line := range logicalLines(string(data)) {
		pkg, ok := parseRequirement(line)
		if !ok {
			continue
		}

		lock.Packages = append(lock.Packages, pkg)
	}

	sortByName(lock.Packages)

	return lock, nil
}

// logicalLines splits the file into requirement lines, having joined
// backslash continuations, stripped comments, and dropped everything that is
// not a requirement: blank lines, pip options (--index-url, --find-links, ...),
// and the -r/-c include directives.
//
// Includes are deliberately not followed. Doing so would make a Requirements
// File a file tree rather than a file, forcing this package to read from the
// git ref or working tree it is being parsed out of; keeping Parse a pure
// function over one file's bytes matches every other parser in the project.
// It also gives the better report for the common layout, where a development
// file opens with "-r requirements.txt": the development group then holds the
// genuinely development-only packages instead of repeating every production
// one (see docs/adr/0009-pip-requirements-as-declared-constraints.md).
func logicalLines(content string) []string {
	joined := strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\\\n", " ")

	var lines []string

	for _, raw := range strings.Split(joined, "\n") {
		line := strings.TrimSpace(stripComment(raw))
		if line == "" || strings.HasPrefix(line, "-") && !isEditable(line) {
			continue
		}

		lines = append(lines, line)
	}

	return lines
}

// isEditable reports whether line is an "-e"/"--editable" requirement, the one
// dash-prefixed form that names a package rather than configuring pip.
func isEditable(line string) bool {
	return strings.HasPrefix(line, "-e ") || strings.HasPrefix(line, "--editable ")
}

// commentPattern matches a comment: a "#" either at the start of the line or
// preceded by whitespace, through to the end. Requiring the whitespace is what
// keeps a "#egg=" fragment inside a VCS URL from being mistaken for one.
var commentPattern = regexp.MustCompile(`(^|\s)#.*$`)

// stripComment removes a trailing or whole-line comment from raw.
func stripComment(raw string) string {
	return commentPattern.ReplaceAllString(raw, "")
}

// requirementPattern matches a plain (non-URL) requirement: a package name,
// optional extras in brackets, and whatever version specifier follows.
// Everything after the first ";" is an environment marker and is captured
// separately by parseRequirement before this runs.
//
// The name must begin and end alphanumeric, as a package name does. That is
// what stops a bare local path from being read as a requirement: "." and
// "./libs/thing" both start with punctuation, so neither matches and both are
// skipped rather than reported under a name normalization would reduce to "-".
var requirementPattern = regexp.MustCompile(`^([A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?)\s*(\[[^\]]*\])?\s*(.*)$`)

// hashOptionPattern matches the --hash options pip-compile --generate-hashes
// appends to a requirement. They are dropped rather than reported: a package
// carries one hash per distributed artifact, so there is no single value to
// put in the Reference field, and a hash moving under an unchanged version is
// not a dependency change but a re-released artifact.
var hashOptionPattern = regexp.MustCompile(`\s*--hash[= ]\S+`)

// parseRequirement turns one logical line into a Package, reporting false for
// a line naming no package the bot can identify - a bare path or "-e ." (a
// local project, whose name lives in its packaging metadata rather than in the
// requirements file), or a URL carrying no "#egg=" fragment.
//
// The environment marker, when present, is kept as part of the Name rather
// than discarded. A marker distinguishes two otherwise identical requirements,
// and pip-compile targeting a range of Python versions routinely emits exactly
// that:
//
//	typing-extensions==4.0.0 ; python_version < "3.8"
//	typing-extensions==4.9.0 ; python_version >= "3.8"
//
// Dropping the marker would collapse those two lines onto one name, silently
// losing one of them; it would also report a marker change, which does decide
// whether a package installs at all, as no change.
func parseRequirement(line string) (lockfile.Package, bool) {
	line = hashOptionPattern.ReplaceAllString(line, "")

	requirement, marker := splitMarker(strings.TrimPrefix(strings.TrimPrefix(line, "--editable "), "-e "))

	if pkg, ok := parseURLRequirement(requirement); ok {
		pkg.Name = withMarker(pkg.Name, marker)
		return pkg, true
	}

	// A bare URL that parseURLRequirement could not name must not fall through
	// to the plain form, which would happily read "https" out of "https://..."
	// as a package name.
	if looksLikeURL(requirement) {
		return lockfile.Package{}, false
	}

	m := requirementPattern.FindStringSubmatch(requirement)
	if m == nil {
		return lockfile.Package{}, false
	}

	name := normalizeName(m[1])
	if name == "" {
		return lockfile.Package{}, false
	}

	return lockfile.Package{
		Name:      withMarker(name+normalizeExtras(m[2]), marker),
		Version:   normalizeSpecifier(m[3]),
		SourceURL: pypiURL(name),
	}, true
}

// directReferencePattern matches PEP 508's direct reference form,
// "mypkg[extra] @ <url>", capturing the name, the extras, and the URL.
var directReferencePattern = regexp.MustCompile(`^([A-Za-z0-9._-]+)\s*(\[[^\]]*\])?\s*@\s*(\S+)$`)

// eggFragmentPattern matches the "#egg=<name>" fragment pip's older URL form
// uses to name the package a URL installs, e.g.
// "git+https://example.com/o/r.git@abc123#egg=mypkg".
var eggFragmentPattern = regexp.MustCompile(`[#&]egg=([A-Za-z0-9._-]+)`)

// parseURLRequirement handles the two forms whose version is a location rather
// than a number: PEP 508's "mypkg @ <url>" and pip's "<url>#egg=mypkg".
//
// The URL is split from the ref it points at, so that a VCS requirement
// repointed at a new commit under an unchanged branch or tag reads as a
// Reference Change (see CONTEXT.md) rather than as two near-identical URLs in
// the version column. This mirrors what npmlock does with a git dependency's
// resolved URL.
func parseURLRequirement(requirement string) (lockfile.Package, bool) {
	var name, url string

	if m := directReferencePattern.FindStringSubmatch(requirement); m != nil {
		name, url = normalizeName(m[1])+normalizeExtras(m[2]), m[3]
	} else if !looksLikeURL(requirement) {
		return lockfile.Package{}, false
	} else {
		url = strings.Fields(requirement)[0]

		m := eggFragmentPattern.FindStringSubmatch(url)
		if m == nil {
			// A URL that never names the package it installs. Reporting it
			// would need a name invented from the filename, which would not
			// match the same package requested any other way.
			return lockfile.Package{}, false
		}

		name = normalizeName(m[1])
	}

	if name == "" {
		return lockfile.Package{}, false
	}

	url = trimFragment(url)
	url, reference := splitVCSRef(url)

	return lockfile.Package{
		Name:      name,
		Version:   url,
		Reference: reference,
		SourceURL: repositoryURL(url),
	}, true
}

// urlSchemePattern matches the leading scheme of a requirement given as a bare
// URL, including pip's "git+https://"-style VCS schemes.
var urlSchemePattern = regexp.MustCompile(`^(?:[a-z0-9]+\+)?(?:https?|git|ssh|file|hg|svn|bzr)://`)

// looksLikeURL reports whether requirement is a bare URL rather than a named
// requirement.
func looksLikeURL(requirement string) bool {
	return urlSchemePattern.MatchString(requirement)
}

// trimFragment removes a URL's "#..." fragment, which carries pip's own
// metadata (#egg=, #subdirectory=, #sha256=) rather than part of the location.
func trimFragment(url string) string {
	if i := strings.Index(url, "#"); i != -1 {
		return url[:i]
	}

	return url
}

// splitVCSRef separates a VCS URL from the ref it is pinned at, which pip
// spells with an "@" after the path, e.g.
// "git+https://example.com/o/r.git@abc123". It returns the URL unchanged and an
// empty ref when there is none, and is careful not to mistake the "@" of a
// "user@host" authority for a ref.
func splitVCSRef(url string) (string, string) {
	i := strings.LastIndex(url, "@")
	if i == -1 {
		return url, ""
	}

	// An "@" belonging to the authority sits before the path, so anything
	// after it still contains a "/".
	if strings.Contains(url[i+1:], "/") {
		return url, ""
	}

	return url[:i], url[i+1:]
}

// vcsSchemePattern matches the "<vcs>+" prefix pip puts on a VCS URL, which is
// pip syntax rather than part of the browsable address.
var vcsSchemePattern = regexp.MustCompile(`^(?:git|hg|svn|bzr)\+`)

// repositoryURL turns a VCS URL into a browsable one, or returns "" for a URL
// that does not address a repository (a direct link to an sdist or a wheel, a
// local file). It is best-effort by design: the field it fills is documented
// as such, and a link that does not resolve is worse than no link.
func repositoryURL(url string) string {
	trimmed := vcsSchemePattern.ReplaceAllString(url, "")
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		return ""
	}

	return strings.TrimSuffix(trimmed, ".git")
}

// pypiURL returns the canonical PyPI project page for a normalized package
// name. PyPI serves this path for every project it hosts, and the PEP 503
// normalized name is exactly the form the path expects - which is what makes
// the link constructible without asking PyPI anything.
//
// It is not the package's repository, which a requirements file never records.
// The project page is where a reviewer finds the release history and the
// project's own links, so it is the useful destination available.
func pypiURL(name string) string {
	return "https://pypi.org/project/" + name + "/"
}

// splitMarker separates a requirement from its environment marker, returning
// the requirement and the marker text without the ";".
func splitMarker(requirement string) (string, string) {
	before, after, found := strings.Cut(requirement, ";")
	if !found {
		return strings.TrimSpace(requirement), ""
	}

	return strings.TrimSpace(before), strings.TrimSpace(after)
}

// withMarker appends an environment marker to a package name, in the spelling
// the report displays.
func withMarker(name, marker string) string {
	if marker == "" {
		return name
	}

	return name + " ; " + marker
}

// namePunctuationPattern matches the runs of "-", "_" and "." that PEP 503
// declares equivalent.
var namePunctuationPattern = regexp.MustCompile(`[-_.]+`)

// normalizeName reduces a package name to its PEP 503 canonical form:
// lowercased, with every run of "-", "_" or "." collapsed to a single "-". The
// canonical form is what makes "zope.interface" and "zope-interface" the same
// package to the diff - without it, a Change Request that merely respells a
// name would report a removal and an addition instead of nothing at all.
func normalizeName(name string) string {
	return namePunctuationPattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
}

// normalizeExtras reduces a bracketed extras list to a canonical, sorted form,
// e.g. "[Redis, auth]" -> "[auth,redis]", and returns "" when there are none.
//
// Extras are part of the package's identity rather than decoration: celery
// and celery[redis] install different things, both may legitimately appear in
// one file, and folding them onto one name would silently drop a line. Sorting
// them means a reordering alone is not reported as a change.
func normalizeExtras(extras string) string {
	inner := strings.TrimSuffix(strings.TrimPrefix(extras, "["), "]")

	var names []string
	for _, extra := range strings.Split(inner, ",") {
		if extra = normalizeName(extra); extra != "" {
			names = append(names, extra)
		}
	}

	if len(names) == 0 {
		return ""
	}

	sort.Strings(names)

	return "[" + strings.Join(names, ",") + "]"
}

// exactPinPattern matches a specifier that is a single "==" pin naming one
// version, and captures that version. It deliberately does not match "==="
// (arbitrary equality, whose operand need not be a version at all), "==" with a
// wildcard, or a pin followed by further clauses: those constrain a version
// without naming one.
var exactPinPattern = regexp.MustCompile(`^==\s*([^\s,*=][^\s,*]*)$`)

// normalizeSpecifier turns the specifier part of a requirement into the
// Version the report shows.
//
// An exact "==" pin loses its operator, leaving a bare version the Ecosystem's
// Version Scheme can order (see CONTEXT.md) so the change reads as an upgrade
// or a downgrade. Every other specifier is kept exactly as written - ">=4.0,<5"
// stays ">=4.0,<5" - because that is the honest answer to what the file says,
// and it is reported as an undifferentiated change. A requirement with no
// specifier at all yields an empty Version.
func normalizeSpecifier(specifier string) string {
	specifier = strings.TrimSpace(specifier)

	if m := exactPinPattern.FindStringSubmatch(specifier); m != nil {
		return m[1]
	}

	return specifier
}

// Compose builds the two-group form of a Lock from a production and a
// development Requirements File, for the case where the operator has declared
// both (see CONTEXT.md: Requirements File). With only a production file there
// is nothing in the file to say its contents are production rather than
// development dependencies, so Parse's Combined result is used as it stands and
// this is not called.
func Compose(production, development lockfile.Lock) lockfile.Lock {
	return lockfile.Lock{
		Packages:    production.Packages,
		PackagesDev: development.Packages,
	}
}

// sortByName sorts packages alphabetically by Name, in place.
func sortByName(packages []lockfile.Package) {
	sort.Slice(packages, func(i, j int) bool {
		return packages[i].Name < packages[j].Name
	})
}
