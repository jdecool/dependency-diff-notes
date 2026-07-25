---
status: accepted
---

# pyproject.toml as a second pip Requirements Format

pip reads dependency state from two shapes of file, not one.
Alongside `requirements.txt`, a project can declare its dependencies in `pyproject.toml`'s PEP 621 `[project.dependencies]` - a TOML table rather than a line-oriented text format, but still a Requirements File in CONTEXT.md's sense: it names constraints, not resolved versions, and gets the same exact-`==`-pin-only Version treatment.

## Scope: PEP 621 only, not Poetry, PDM, or uv

`pyproject.toml` is a shared file, not a shared schema.
`[tool.poetry.dependencies]`, `[tool.pdm...]` and their equivalents are proprietary to their own tools, pair with their own real Lockfiles (`poetry.lock`, `pdm.lock`, `uv.lock`), and CONTEXT.md already reserves them as Ecosystems of their own, distinct from pip.
This work reads only `[project.dependencies]`, the standardized form pip itself consumes via PEP 517/518 builds.
Reading a proprietary section under the pip Ecosystem would mean reporting a Dependency Change for a Lockfile-backed tool as if it were pip's own declared constraint - the same category error CONTEXT.md's Ecosystem entry already warns against.

`[project.optional-dependencies]` is not read either.
Its entries are project-defined installable extras (`docs = ["sphinx"]`), not dependencies of the project itself - conditionally installed only when a consumer requests that extra.
Reporting them as unconditional Dependency Changes would overstate what a plain install actually pulls in.

## The conflict, and its escape hatch

`requirements.txt` and `pyproject.toml` (with `[project.dependencies]` present) coexisting at the same ref is a conflict, checked independently per ref exactly as Dependency File presence already is (see CONTEXT.md: Dependency File).
It is refused rather than resolved by a fixed priority or a merge, for the same reason two JavaScript Lockfiles at the same ref are refused (`docs/adr/0005-ecosystem-allowlist.md`): silently picking one, or merging both, would assert a resolution about which file is authoritative that the repository itself doesn't state.

The JS family's own escape hatch - restricting Considered Ecosystems - doesn't reach this conflict, because it operates at Ecosystem granularity and both files belong to the same Ecosystem, pip.
`--pip-requirements-format=requirements|pyproject` (env `DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_FORMAT`) is the operator's statement of which one is authoritative; once set, the other format is never read at all, at either ref, so it cannot conflict.
`--pip-pyproject-path` (env `DEPENDENCY_DIFF_NOTES_PIP_PYPROJECT_PATH`, default `pyproject.toml`) gives the file its own configurable location, matching every other Dependency File.

A project with `dynamic = ["dependencies"]` in `[project]` is treated as pip being inactive at that ref, the same as the file being absent.
PEP 621 sanctions this shape deliberately - the real list is computed by the build backend, and genuinely isn't in the file to read.
Reporting zero dependencies would lie by omission; failing the run would treat a spec-legal file as an operator error it isn't.

## Production and Development, without a second file

`requirements.txt` records no production/development distinction of its own, which is why `--pip-dev-requirements-path` exists (`docs/adr/0009-pip-requirements-as-declared-constraints.md`).
`pyproject.toml` can: PEP 735's `[dependency-groups]` exists specifically for non-installable dev-tooling dependencies.
Every group in the table is flattened into one Development bucket, undifferentiated, the same treatment `[project.dependencies]` already gets for Production - there is no standard single group name (`test`, `lint`, `docs`, `dev` are all in use) to single one out as *the* dev group.
An `{include-group = "..."}` reference is resolved transitively rather than skipped: unlike `requirements.txt`'s `-r`/`-c`, it never leaves the file being parsed, so following it doesn't compromise `Parse` staying a pure function over one file's bytes the way following a `-r` into a second file would.

`--pip-dev-requirements-path` is a hard error whenever `pyproject.toml` is the format actually in effect - forced by `--pip-requirements-format=pyproject`, or arrived at by the default per-ref detection when only `pyproject.toml` exists.
The flag's meaning, "read a second file because this one can't say," doesn't hold once the file can say for itself, and the two mechanisms are never combined: an operator who has migrated to `pyproject.toml` but left the flag set from a `requirements.txt` era learns about it rather than getting a silently ignored flag or a silently merged result that depends on which files happen to exist in the repo that run.

## The dependency this needs

Parsing TOML needs a third-party library; the standard library has none.
We add `github.com/BurntSushi/toml`, the long-established default for Go TOML parsing, over `github.com/pelletier/go-toml/v2`: this bot only decodes into a struct once per parse, so the newer library's larger feature surface (streaming, partial decode) buys nothing here, and `BurntSushi/toml`'s longer track record is the more relevant property for a dependency with no seam package of its own.

Unlike `internal/pep440` (`docs/adr/0010-pep440-comparison-dependency.md`), there is no wrapper package.
`internal/pipreq` is already the seam: it is the only package that constructs a pip `lockfile.Lock`, both Requirements Formats live in it, and the shared PEP 508 requirement-string parsing (extras, markers, PEP 503 name canonicalization) both formats need is what makes a second package the wrong split - one Ecosystem, one package, as every other Ecosystem in this bot already is.
