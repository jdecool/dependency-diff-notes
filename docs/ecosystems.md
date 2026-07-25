# Ecosystem notes

The bot reads dependency state per Ecosystem from that Ecosystem's Dependency File: Composer (PHP) from `composer.lock`, npm (JavaScript) from `package-lock.json`, pnpm (JavaScript) from `pnpm-lock.yaml`, Yarn (JavaScript) from `yarn.lock`, pip (Python) from `requirements.txt` or `pyproject.toml`, and uv (Python) from `uv.lock`.
Most of that reading is uniform, but pnpm, Yarn, pip and uv have format-specific behavior worth calling out.

An Ecosystem is named after its package manager, never its language.
pip and uv are two of Python's several, so a future Poetry or PDM would be an Ecosystem of its own rather than a variant of either.

## pnpm lockfileVersion support

The bot reads `pnpm-lock.yaml` across pnpm's three lockfile formats: `5.x`, `6.0`, and `9.0` (there is no `7.0`/`8.0` lockfileVersion, despite pnpm CLI majors 7 and 8 existing).
lockfileVersion 9.0 (pnpm ≥9, the current major version) dropped the per-package `dev` flag entirely — see [pnpm lockfile schema](pnpm-lockfile-schema.md) — so a pnpm section only gets the Production/Development split on `5.x`/`6.0` Lockfiles; a `9.0` Lockfile reports a single undifferentiated Dependencies group instead, unlike Composer's `composer.lock` and npm's `package-lock.json`, which always split.

## Yarn support

The bot reads `yarn.lock` across both of Yarn's incompatible formats: Classic (v1) and Berry (v2+) — see [yarn lockfile schema](yarn-lockfile-schema.md).
Neither format records a production-vs-development distinction per package (that information lives only in `package.json`, which the bot does not read), so a Yarn section always reports a single undifferentiated Dependencies group, regardless of format.

## pip support

pip is the only Ecosystem whose Dependency File is not a Lockfile (uv, the other Python Ecosystem, has one — see below).
It reads either of two Requirements Formats: `requirements.txt`, a line-oriented text format, or `pyproject.toml`'s PEP 621 `[project.dependencies]`, a TOML table.
Both record the constraints a project *declares*, not the versions they resolved to, and that shapes what a pip section can say.

### Which format is read

By default the bot auto-detects the format per ref: it checks which of `requirements.txt` and `pyproject.toml` is present, independently at the merge-base and at the Change Request's current commit.
Both present at the same ref is a conflict the bot refuses to guess about, and fails the run — set `--pip-requirements-format=requirements` or `--pip-requirements-format=pyproject` to say which one is authoritative; the other is then never read at all, at either ref, so it cannot conflict.

`pyproject.toml` reads only PEP 621's `[project.dependencies]` — not `[tool.poetry.dependencies]`, `[tool.pdm...]`, or any other `[tool.*]` section, which belong to their own tools (and their own future Ecosystems), and not `[project.optional-dependencies]`, whose entries are conditionally installed extras rather than unconditional dependencies.
A `pyproject.toml` declaring `dynamic = ["dependencies"]` is treated as pip being inactive at that ref: PEP 621 sanctions computing the real list at build time, so there is nothing in the file to read.
See [ADR 0011](adr/0011-pyproject-toml-requirements-format.md).

### Versions and constraints share a column

Only an exact `==` pin names a single version.
It is reported as a bare version, so it gets an upgrade or downgrade arrow like any other Ecosystem:

| Package | Change | Version |
|---|---|---|
| django | ⬆️ Upgraded | 4.2.10 → 4.2.11 |

Anything else is reported exactly as written, as an undifferentiated change, because there is no resolved version for the bot to compare:

| Package | Change | Version |
|---|---|---|
| requests | 🔄 Changed | &gt;=2.0,&lt;3 → &gt;=2.31,&lt;3 |

A file produced by `pip-compile` or `pip freeze` is fully pinned, so every row gets a direction.
A hand-written file mixes the two, and nothing in the table distinguishes a resolved version from a constraint.
See [ADR 0009](adr/0009-pip-requirements-as-declared-constraints.md).

Directions follow PEP 440, not Semantic Versioning, so `1.0rc1`, `1.0.post1`, `1!2.0` and versions with four or more segments all order correctly.

### Development dependencies

When the format is `requirements.txt`: it carries no production/development distinction, and there is no standard name for the second file that would supply one.
So `--pip-dev-requirements-path` has no default:

- **Unset** (the default): one undifferentiated `Dependencies` group.
- **Set**, e.g. `--pip-dev-requirements-path=requirements-dev.txt`: the usual Production/Development split.
- Setting it alongside `pyproject.toml` (below) is a configuration error, since `pyproject.toml` supplies its own split.

When the format is `pyproject.toml`: the file supplies the split itself.
`[project.dependencies]` is Production; every group in PEP 735's `[dependency-groups]` is Development, flattened into one bucket (there is no standard single group name — `test`, `lint`, `dev` are all in use — to single one out as canonical).
An `{include-group = "..."}` reference is followed transitively, since — unlike `requirements.txt`'s `-r` — it never leaves the file being parsed.

### What is read and what is skipped

`requirements.txt`'s `-r` and `-c` include directives are **not followed**; each file is read on its own.
This is usually what you want: a development file opening with `-r requirements.txt` then reports only its genuinely development-only packages, instead of repeating every production package in both groups.
If your requirements live in a layered `requirements/` directory, point `--pip-requirements-path` at the file you care about.

Also skipped: comments, pip options (`--index-url`, `--find-links`, ...), `--hash=` values, and lines naming no package (`-e .`, a bare path, or a URL with no `#egg=` fragment).

Extras and environment markers are part of a package's identity, since either can distinguish two lines that would otherwise collapse onto one name:

| Requirement | Reported as |
|---|---|
| `celery[Redis, auth]==5.3.0` | `celery[auth,redis]` |
| `pywin32==306 ; sys_platform == "win32"` | `pywin32 ; sys_platform == "win32"` |
| `zope.interface==5.4.0` | `zope-interface` (PEP 503 normalized) |

A VCS requirement has its URL split from the ref it points at, so repointing a branch pin at a new commit reads as a change of reference rather than two near-identical URLs:

| Requirement | Version | Reference |
|---|---|---|
| `mypkg @ git+https://github.com/acme/mypkg.git@1f2e3d4` | `git+https://github.com/acme/mypkg.git` | `1f2e3d4` |

Package names link to their PyPI project page, or to the repository for a VCS requirement.

## uv support

uv's Dependency File is `uv.lock`, and only `uv.lock` — never `pyproject.toml`, which is pip's file.
Unlike `requirements.txt` and `pyproject.toml`, `uv.lock` is a true Lockfile: it names a fully resolved, transitive dependency graph, so a uv section can always show a resolved version, and gets a Change Direction like Composer, npm, pnpm and Yarn.

### uv takes precedence over pip

Every uv project also has a `pyproject.toml` with `[project.dependencies]` — the same file pip's `pyproject.toml` Requirements Format reads.
When `uv.lock` is present at a ref, pip is inactive there entirely, whichever Requirements Format it would otherwise have read: `uv.lock` is a resolved lock of the same declared constraints, so reporting both would report the same dependencies twice, in two different vocabularies.
This is checked per ref, and only when uv is itself active and Considered.
The bot writes a line to its output whenever this fires, and `--ecosystems` is the escape hatch: excluding `uv` (e.g. `--ecosystems=composer,pip`) restores pip's own reading.
See [ADR 0012](adr/0012-ecosystem-precedence.md).

### Development dependencies are a graph walk

`uv.lock` carries no per-package `dev` flag, but the split is still computed rather than read off a field or a second file: Production is every package reachable from the repository's own local packages (the root project, and any workspace member) through their declared dependencies; Development is everything additionally reachable through those same local packages' development dependency groups (every group flattened together) that isn't already Production.
A package reachable both ways is reported as Production.
See [ADR 0013](adr/0013-uv-lockfile-ecosystem.md).

### Extras are followed only when requested

An extra (`requests[socks]`) is only walked when a real dependency edge requests it — `pysocks` becomes a reported Production dependency because `requests[socks]` genuinely installs it, but the root project's own extras are never reported, since nothing depends on the root package to request them.

### Forked versions fold into one row

`uv.lock` resolves every supported Python version and platform in one file, so the same package can appear several times, resolved to different versions.
These forks are folded into a single row, comma-joined and PEP 440 sorted (e.g. `2.32.5, 2.34.2`), rather than reported as separate packages — a joined value reports no Change Direction, since a fork is an undifferentiated change, not an upgrade or a downgrade.

### What is read and what is skipped

The root project, every workspace member, and a non-editable local path dependency are never reported as rows — their version moves when the author edits the repository, not when a dependency changes.
A git-sourced dependency has its Version, Reference and a browsable repository URL reported, the same as npm's and pip's git dependencies.
A direct URL dependency (a link straight to a wheel or sdist) is reported with no link, since there is no browsable page to point to.
