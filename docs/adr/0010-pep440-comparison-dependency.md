---
status: accepted
---

# External PEP 440 dependency for pip upgrade/downgrade detection

Reporting a pip Dependency Change as an upgrade or a downgrade requires ordering two Python version labels, which follow PEP 440 rather than Semantic Versioning.
`internal/semver` cannot do it for shapes that are entirely ordinary in Python.

The good news, established before deciding anything, is that it never gets one *wrong*: `golang.org/x/mod/semver` rejects these labels outright, so `Compare` reports `ok=false` and the bot falls back to an undifferentiated change.

| Version pair | `internal/semver` |
|---|---|
| `2.30.0` to `2.31.0` | orders correctly |
| `2023.7.22` to `2023.11.17` | orders correctly |
| `1.0.0` to `1.0.1rc1` | rejected, no direction |
| `1.0` to `1.0.post1` | rejected, no direction |
| `1.0.0.1` to `1.0.0.2` | rejected, no direction |
| `1!1.0` (epoch) | rejected, no direction |

So reuse was safe but incomplete, and doing nothing was a genuine option.
We add `github.com/aquasecurity/go-pep440-version`, wrapped in `internal/pep440`, and report directions correctly on all of those.

## Why a dependency rather than hand-rolling

This follows the line ADR 0004 drew and ADR 0007 reaffirmed.
ADR 0001 and 0003 hand-rolled the GitLab and GitHub clients because the bot fully controls the tiny API surface it talks to.
ADR 0004 took `gopkg.in/yaml.v3` because YAML is a general-purpose format the bot does not control the shape of, where subtly wrong parsing is a correctness risk not worth taking on.

PEP 440 falls on the ADR 0004 side, and further along it than Semantic Versioning does.
Its ordering rules cover an epoch segment, release segments of arbitrary length, three separate pre-release spellings that normalize onto each other (`alpha`/`a`, `beta`/`b`, `c`/`rc`/`pre`/`preview`), post-releases, dev-releases which sort before everything else at their level, and local version segments compared component-wise with numeric components sorting after alphanumeric ones.
That is a specification to implement, not a comparison to write.

## The cost, recorded deliberately

This is a materially weaker dependency than the two the project already carries.
`golang.org/x/mod` is maintained by the Go team under the toolchain's release discipline, and `gopkg.in/yaml.v3` is long-established and widely relied upon.
`github.com/aquasecurity/go-pep440-version` is Apache-2.0 licensed, but has 12 stars and 22 commits, and brings `github.com/aquasecurity/go-version` and the deprecated `golang.org/x/xerrors` with it.

The alternative examined was `github.com/quay/claircore/pkg/pep440`, which has the cleaner API and a serious project behind it, but its `Version` type reaches back into the claircore root package, so importing that one comparator takes a dependency on the whole of a vulnerability scanner.
That footprint is worse than the provenance problem it solves.

Two things make the risk acceptable:

- **The blast radius is small.** Change Direction is presentation only, and CONTEXT.md says so: it is not a fourth kind of change alongside addition, removal and update. If this package were to misbehave or be abandoned, what degrades is an arrow in one column, not the correctness of the report.
- **`internal/pep440` is the seam.** Nothing outside it imports the third-party package. It exposes `Compare(a, b string) (int, bool)`, identical to `internal/semver`'s, so replacing the implementation - with another library or with a hand-rolled comparator - touches one file. Its tests assert PEP 440 behaviour, not the library's API, so they survive that replacement.

## Dispatch

Which comparator applies is decided by the Ecosystem's **Version Scheme** (see CONTEXT.md), a method on `lockfile.Ecosystem`, not by trying `semver` first and falling back to `pep440`.

The fallback chain was rejected despite needing no signature change.
It would apply PEP 440 rules to Composer and npm labels, asserting that a version scheme is whatever happens to parse, when the bot always knows exactly which Ecosystem it read a label from.
Naming the scheme on the Ecosystem also means a future Python Ecosystem (Poetry, uv, PDM) declares PEP 440 by construction, rather than by someone remembering to extend a switch statement elsewhere.
