---
status: accepted
---

# Ecosystem Precedence between uv and pip

uv is a new Ecosystem (see `docs/adr/0013-uv-lockfile-ecosystem.md`) whose Dependency File is `uv.lock`.
Every uv project also carries a `pyproject.toml` with `[project.dependencies]` - the same file pip's pyproject.toml Requirements Format reads (see `docs/adr/0011-pyproject-toml-requirements-format.md`).
So on an ordinary uv project, both Ecosystems detect themselves as active at the same ref: pip from `pyproject.toml`, uv from `uv.lock`.

This is not the JavaScript Lockfile conflict (see CONTEXT.md: Lockfile).
That conflict is a genuine ambiguity - the bot cannot tell which of two competing package managers is actually in use, and refuses to guess.
Here there is no ambiguity at all: `uv.lock` next to `pyproject.toml` is uv working exactly as designed, and the two sections would not contradict each other, they would duplicate each other - pip's declared constraints and uv's fully resolved, transitive graph describing the same dependencies twice, in two different vocabularies, in the same report.
Failing the run the way `docs/adr/0011-pyproject-toml-requirements-format.md` treats the pip-internal conflict was considered and rejected: it would fail on every stock uv project out of the box, which disqualifies it outright.
Reporting both sections was also considered and rejected: a reader would see the same package twice under two headings with different values (declared vs. resolved, direct-only vs. transitive), and would have to already know pip's rows are a subset of uv's to make sense of it - the same reasoning that keeps a Dependency Report to a single Report Destination applies here.

## Decision: uv.lock present at a ref makes pip inactive there

We introduce **Ecosystem Precedence** (see CONTEXT.md): when `uv.lock` is present at a ref, pip is inactive at that ref, full stop - whichever Requirements Format it would otherwise have read, and regardless of `--pip-requirements-format`.
`uv.lock` is proof that `pyproject.toml` is uv's input, not pip's, at that ref: it is a resolved lock of the same declared constraints pip would otherwise report, strictly more informative (resolved rather than declared, transitive rather than direct-only).

The check is per ref, like every other Ecosystem's activity (see CONTEXT.md: Dependency File) - not a single combined check across the merge-base and the Change Request's current commit.
A ref migrating onto uv (base has no `uv.lock`, head does) is unremarkable under this rule: pip reports normally at the base, uv reports normally at the head, and the two sections simply belong to different sides of the diff.

The check only fires when uv is itself both Considered and active (see CONTEXT.md: Considered Ecosystems).
This is what gives the operator an escape hatch with no new flag needed: `--ecosystems` already excludes an Ecosystem for the whole run, so `--ecosystems=composer,pip` drops uv entirely, and pip's own reading (declared constraints, whichever Requirements Format is present) comes back exactly as it was before uv Ecosystem support existed.
A dedicated flag, the way `--pip-requirements-format` resolves pip's own internal conflict, would be solving a problem `--ecosystems` doesn't already solve - that flag exists because `--ecosystems` operates at Ecosystem granularity and both pip's formats belong to the *same* Ecosystem; here the two sides of the precedence are two different Ecosystems, exactly the granularity `--ecosystems` already operates at.

Suppression is whole-Ecosystem, not per-format: `uv.lock` next to a `requirements.txt` (e.g. one `uv pip compile`d for a Docker build) is also suppressed, not just `pyproject.toml`.
A narrower rule - suppress only the pyproject.toml format, leave requirements.txt alone - was considered and rejected: it would need to define what `--pip-requirements-format=pyproject` means once uv.lock has already taken pyproject.toml away, which is either a silent no-op or a new error either way, and it breaks the one-sentence statement of the rule for a shape (a hand-maintained requirements.txt genuinely diverging from what uv resolves) we have no evidence is common enough to justify the complexity.

The bot writes one line to its human-facing output whenever the rule actually fires, per ref: this is the one place in the whole model where one Ecosystem's presence silently changes another Ecosystem's activity, so an operator who expected a pip section and doesn't see one should not have to go read an ADR to find out why.

## This generalizes beyond uv

The reasoning is not uv-specific: any future Ecosystem that pairs a real Lockfile with the same `pyproject.toml` pip reads declared constraints from - Poetry (`poetry.lock`), PDM (`pdm.lock`) - will take precedence over pip for the identical reason.
Ecosystem Precedence is named and specified generally in CONTEXT.md rather than as a uv-specific rule, so adding one of those Ecosystems later is "cite this ADR" rather than rediscovering the argument.
