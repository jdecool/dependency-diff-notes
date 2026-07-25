---
status: accepted
---

# uv.lock as a Lockfile-backed Python Ecosystem

uv is a new Ecosystem (see CONTEXT.md).
Its Dependency File is `uv.lock` only - never `pyproject.toml`, which is pip's file (see `docs/adr/0012-ecosystem-precedence.md` for what happens when both are present).
`uv.lock` is a true Lockfile, the first Python one: unlike `requirements.txt` and `pyproject.toml`, it names a fully resolved, transitive dependency graph, not declared constraints.
That graph is what this ADR is about - reading it correctly turned out to need more than parsing `composer.lock` or `package-lock.json` ever did, because `uv.lock` is a single file resolving every supported Python version and platform at once, not a snapshot of one resolution.

## The Production/Development split is a graph walk, not a field

Every other Lockfile-backed Ecosystem reads its split off a field: Composer's `packages`/`packages-dev`, npm's and pnpm 5.x/6.0's per-package `dev` flag.
`uv.lock` carries no such field.
But unlike pnpm 9.0 (which also dropped its flag, and reports one undifferentiated group instead - see CONTEXT.md: Production dependencies / Development dependencies), the information genuinely is in the file: the root project's own `dependencies` and `dev-dependencies` name the roots, and every package's own `dependencies` names its outgoing edges, so the whole graph needed to compute reachability is present.
CONTEXT.md's stated policy for pnpm 9.0 is "the bot does not walk" its per-workspace-importer structure - but that was never a project-wide rule, only a description of what pnpm 9.0's own missing information costs.
`uv.lock` earns a different treatment because it doesn't have the same gap: the Report Fold feature exists specifically to hide Development noise, and Python dev tooling (`ruff`, `pytest`, `mypy`) churns hard enough that a Combined section would defeat it entirely.

We compute Production as every package reachable from the repository's own local packages' `dependencies`, and Development as everything additionally reachable from those same local packages' `dev-dependencies` groups (every group in the table flattened together - `uv.lock` normalizes both uv's own dev-dependencies convention and PEP 735 `[dependency-groups]` into this same per-group shape, so there is exactly one thing to read regardless of which the project actually used) that isn't already Production.
A package reachable both ways is reported as Production, the same tie-break npm's own `dev` flag makes when a package is both a direct production dependency and a transitive dev one.

"The repository's own local packages" is every package whose `source` is `virtual`, `editable`, or `directory` - not a single named root.
A single-project repository has exactly one such package (typically at `source = { editable = "." }` or `{ virtual = "." }`), so the rule reduces to "the root project's own dependencies" in the common case.
A uv workspace can have several - the top-level project (if it has one) plus every member - and each contributes its own `dependencies`/`dev-dependencies` as additional roots.
This matters concretely: a workspace whose top-level `pyproject.toml` declares only `[tool.uv.workspace]` and no `[project]` table has *no* root package entry in `uv.lock` at all - seeding roots from a single named root would silently report nothing for that shape, which we confirmed against a real `uv lock` run before settling on "every local package" as the rule.

## Extras are followed only when a requesting edge names them

`docs/adr/0011-pyproject-toml-requirements-format.md` excludes `[project.optional-dependencies]` from pip's `pyproject.toml` reading, reasoning that an extra is "conditionally installed only when a consumer requests that extra" and reporting it unconditionally would overstate what a plain install pulls in.

`uv.lock` lets us honor that same principle more precisely than pip's own file can, because it records *whether* a consumer requested the extra: an edge into a package can carry `extra = ["socks"]`, and that package's own `[package.optional-dependencies]` table is where the group it names lives.
We follow an optional-dependencies group only when a traversed edge actually requests it.
Concretely: `requests[socks]` as a production dependency makes `pysocks` (inside `requests`'s own optional-dependencies) Production, because a real edge requests it - while the root project's own `[project.optional-dependencies]` groups are never reported, because nothing in the graph ever depends on the root package, so no edge ever requests them.
One rule reproduces ADR 0011's verdict for the root case without a special case for it, while still reporting what a plain install of a dependency-with-extras genuinely pulls in.

## Forked versions fold into one row

Because `uv.lock` resolves every supported Python version and platform in a single file, the same package name can appear as several `[[package]]` entries - "forks" - each resolved to a different version, current under a different subset of `resolution-markers`.
`markers` are never read by this parser: folding every fork of a name into one row, regardless of marker, is simpler and avoids two problems a marker-aware treatment would have.
First, `resolution-markers` is resolver-derived and volatile - widening `requires-python` reshuffles marker sets across dozens of packages with no version having actually moved, and reporting each marker set as a separate identity would turn a routine `requires-python` bump into a wave of spurious add/remove pairs.
Second, using the marker set as part of the reported Name (the way `pipreq` uses a hand-authored PEP 508 environment marker) would put several long marker expressions into the report's Name column for every forked package, which is far noisier than pip's markers - those are written once by a human and rarely change; `uv.lock`'s are resolver output and can change on every `uv lock` run.

A forked package's Version becomes its distinct version values, deduplicated and PEP 440 sorted, comma-joined (`2.32.5, 2.34.2`); a Reference (for a forked git dependency) folds the same way.
A single, unforked value is left bare rather than wrapped, so the ordinary case - a name uv did not fork - keeps a directly comparable version and still gets a Change Direction (see CONTEXT.md) exactly as before.
A joined, multi-value string is deliberately not a valid version under any Version Scheme, so `pep440.Compare` already reports it as unorderable and the existing "no Direction when unorderable" handling (see CONTEXT.md: Change Direction) applies with no changes to `dependencydiff` at all - a fork is reported as an undifferentiated change, not a guessed-at upgrade or downgrade, for the same reason a pip version range is.

## Which source kinds are reported

`uv.lock` lists every node needed to resolve the graph, including ones this bot must never report: the root project and every workspace member (`source = { virtual = ... }` or `{ editable = ... }`), and a non-editable local path dependency (`source = { directory = ... }`).
These are walked (their own `dependencies` are expanded, so what they depend on is still reachable) but never reported as rows: their version moves when the author edits the repository, not when a dependency changes, and that change is already visible in the Change Request's own diff - the same reasoning behind npmlock's `Link` skip and pipreq's `-e .` skip.
`registry`, `git`, and `url` sources are reported.
A `url` source (a direct link to a wheel or sdist) gets no `SourceURL`: unlike a VCS URL, there is no browsable repository to link to, and this project's existing stance (see `pipreq`) is that no link beats a broken one.

## Version gate

`uv.lock` carries two version fields: `version` (the format's breaking version, currently `1`) and `revision` (a backwards-compatible refinement within it - already `1 -> 2 -> 3` without changing anything this parser reads).
We gate on `version` only, hard-erroring on anything else and naming what was found and what is supported - the same treatment `pnpmlock` gives `lockfileVersion`.
Gating on `revision` too was considered and rejected: it is uv's own documented backwards-compatible axis, and pinning to it would fail every run on a perfectly readable lock the next time uv ships a routine refinement.
Not gating at all was also considered and rejected: a genuinely incompatible future `version` would then be parsed into a plausible-looking but wrong report instead of a clear error, which is exactly the failure mode the pnpm precedent exists to prevent.
A source table this parser does not recognize at all - a future `revision` adding a new source kind - is treated as unreported rather than an error, for the same reason: silently not reporting an unknown shape is preferable to failing the run over a change uv itself calls backwards-compatible.

## Package layout: `internal/uvlock`, not an extension of `internal/pipreq`

`docs/adr/0011-pyproject-toml-requirements-format.md` states the project's rule plainly: one Ecosystem, one package.
Whether `uv.lock` parsing belonged in a new `internal/uvlock` or as a third format inside `internal/pipreq` (which already houses two pip Requirements Formats) was worth checking against the facts rather than assuming, since ADR 0011 also argues `pyproject.toml` belongs in `pipreq` specifically *because* it shares parsing with `requirements.txt`.
It doesn't share that parsing: `uv.lock` package names arrive already PEP 503 normalized (uv does this itself), so `pipreq`'s name-normalization has nothing to do; and `uv.lock`'s dependency edges are structured TOML (`{ name = "requests", extra = ["socks"] }`), not PEP 508 requirement strings, so the shared requirement-string grammar ADR 0011 cites as `pipreq`'s reason to hold both pip formats together does not apply here at all.
The only genuine overlap is a one-line `pypiURL` helper, restated rather than imported - cheaper than making one Ecosystem's package depend on another's for a string concatenation.
`internal/uvlock` imports only `internal/lockfile` and `internal/pep440` (for `foldVersions`' ordering).
