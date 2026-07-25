# Ecosystem notes

The bot reads dependency state per Ecosystem from that Ecosystem's Dependency File: Composer (PHP) from `composer.lock`, npm (JavaScript) from `package-lock.json`, pnpm (JavaScript) from `pnpm-lock.yaml`, Yarn (JavaScript) from `yarn.lock`, and pip (Python) from `requirements.txt`.
Most of that reading is uniform, but pnpm, Yarn and pip have format-specific behavior worth calling out.

An Ecosystem is named after its package manager, never its language.
pip is one of Python's several, so a future Poetry or uv would be an Ecosystem of its own rather than a variant of this one.

## pnpm lockfileVersion support

The bot reads `pnpm-lock.yaml` across pnpm's three lockfile formats: `5.x`, `6.0`, and `9.0` (there is no `7.0`/`8.0` lockfileVersion, despite pnpm CLI majors 7 and 8 existing).
lockfileVersion 9.0 (pnpm ≥9, the current major version) dropped the per-package `dev` flag entirely — see [pnpm lockfile schema](pnpm-lockfile-schema.md) — so a pnpm section only gets the Production/Development split on `5.x`/`6.0` Lockfiles; a `9.0` Lockfile reports a single undifferentiated Dependencies group instead, unlike Composer's `composer.lock` and npm's `package-lock.json`, which always split.

## Yarn support

The bot reads `yarn.lock` across both of Yarn's incompatible formats: Classic (v1) and Berry (v2+) — see [yarn lockfile schema](yarn-lockfile-schema.md).
Neither format records a production-vs-development distinction per package (that information lives only in `package.json`, which the bot does not read), so a Yarn section always reports a single undifferentiated Dependencies group, regardless of format.

## pip support

pip is the one Ecosystem whose Dependency File is not a lockfile.
`requirements.txt` records the constraints a project *declares*, not the versions they resolved to, and that shapes what a pip section can say.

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

### Development dependencies are opt-in

`requirements.txt` carries no production/development distinction, and there is no standard name for the second file that would supply one.
So `--pip-dev-requirements-path` has no default:

- **Unset** (the default): one undifferentiated `Dependencies` group.
- **Set**, e.g. `--pip-dev-requirements-path=requirements-dev.txt`: the usual Production/Development split.

### What is read and what is skipped

`-r` and `-c` include directives are **not followed**; each file is read on its own.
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
