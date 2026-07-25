# dependency-diff-notes

A bot that reports dependency changes on a Change Request, so authors and reviewers can see every package addition, removal, or version change at a glance.

**Supported ecosystems**: Composer (PHP), npm, pnpm, and Yarn (all three JavaScript), and pip and uv (both Python).

## Language

**Forge**:
A code-hosting platform that hosts a Change Request and accepts a Bot Comment.
GitLab and GitHub are the two Forges this bot supports.
_Avoid_: provider, platform, SCM

**Change Request**:
A proposal to merge one branch into another on a Forge — a GitLab Merge Request or a GitHub Pull Request.
The bot computes Dependency Changes between the merge-base of the Change Request's target branch and its current commit.
_Avoid_: merge request, pull request, MR, PR (each is the Forge-specific term; use them only when a sentence is specifically about that one Forge)

**Ecosystem**:
A (language, package manager) pairing the bot can read dependency state from, identified by the Dependency File format it produces: Composer (PHP); npm, Yarn, and pnpm (all three JavaScript); pip and uv (both Python).
An Ecosystem is named after its package manager, never its language, because a language may have several: pip and uv are two of Python's, alongside Poetry, PDM and Pipenv, which would each be an Ecosystem of its own.
A Change Request may involve more than one Ecosystem at once (e.g. a Composer backend and an npm frontend in the same repository) — each active Ecosystem gets its own section of the same Dependency Report, except where Ecosystem Precedence says otherwise (see below).
_Avoid_: language, package manager (each names one half of the pairing; use them only when a sentence is specifically about that one half); Python (names a language, not an Ecosystem - say pip or uv)

**Dependency File**:
The file an Ecosystem's dependency state is read from, of which there are two kinds: a Lockfile, which records resolved versions, and a Requirements File, which records declared constraints.
Which kind an Ecosystem has is what decides how much a Dependency Change can say - a Lockfile always names the version a package resolved to, a Requirements File often names only a range it must fall within.
An Ecosystem is active for a given ref when its Dependency File exists at that ref; detected independently at the merge-base and at the Change Request's current commit (see Dependency Change), not as a single combined check - a Change Request that migrates from one Ecosystem to another (e.g. Yarn to pnpm) is not a conflict, since the two files never coexist at the same ref.
_Avoid_: lockfile (as an umbrella for both kinds - a Requirements File locks nothing), manifest, dependency manifest

**Lockfile**:
The kind of Dependency File recording a project's exact resolved dependency state for one Ecosystem: `composer.lock` (Composer), `package-lock.json` (npm), `yarn.lock` (Yarn), `pnpm-lock.yaml` (pnpm), `uv.lock` (uv).
Every Ecosystem but pip has one; uv's is the first Python one, and unlike pip's Requirements File it names a fully resolved, transitive dependency graph rather than declared constraints.
Two Lockfiles of different JavaScript package managers coexisting at the *same* ref (e.g. both `yarn.lock` and `package-lock.json` present at HEAD) is a genuine conflict the bot refuses to guess about, and fails the run instead of picking one — reachable between any two of npm, Yarn, and pnpm, since all three are implemented; neither Composer, pip, nor uv participates in this conflict, since their Dependency Files don't compete for the same role.
An operator can pre-empt this conflict by restricting the Considered Ecosystems (see below) to keep at most one JavaScript Ecosystem — the excluded one is then dropped for the whole run and never competes for the role.
uv.lock coexisting with a pip Requirements File is not this conflict either — the two Ecosystems don't compete for the same role, they compete for whether pip has one at all (see Ecosystem Precedence).

**Requirements File**:
The kind of Dependency File recording the constraints a project *declares* rather than the versions those constraints resolved to: pip's, read from either of two Requirements Formats (see below), and the only Ecosystem of this kind so far.
Only an exact `==` pin names a single version; a range (`>=4.0,<5`), a compatible-release operator (`~=2.31.0`), or a bare package name constrains a version without naming one, and is reported verbatim as an undifferentiated change rather than guessed at.
This is why a pip section can show `>=4.0,<5` in the same column another row shows `4.2.11`: the two say different kinds of thing, and the bot does not have the resolution that would reconcile them.
_Avoid_: requirements lockfile, pip lockfile (both imply a resolution it does not record)

**Requirements Format**:
The shape a pip Requirements File takes: `requirements.txt`, a line-oriented text format, or `pyproject.toml`'s PEP 621 `[project.dependencies]`, a TOML table.
Both name the same kind of thing (declared constraints) and share the same PEP 508 requirement-string grammar (name, extras, marker, version specifier), but only `pyproject.toml` can also carry PEP 735's `[dependency-groups]`, which is what lets it supply the Production/Development split on its own (see below).
The two coexisting at the same ref is a conflict the bot refuses to guess about and fails the run over, the same as two JavaScript Lockfiles at the same ref (see Lockfile) - resolved by `--pip-requirements-format`, which names the one to read and stops the other from being read at all (see `docs/adr/0011-pyproject-toml-requirements-format.md`).
`requirements.txt`'s `-r`/`-c` include directives are not followed, since following them would turn a Dependency File into a file tree; `pyproject.toml`'s `[dependency-groups]` `include-group` references are followed, since they never leave the file being parsed.
A `pyproject.toml` declaring `dynamic = ["dependencies"]` is treated as pip being inactive at that ref: PEP 621 sanctions computing the real list at build time, outside the file, so there is nothing there to read rather than nothing there by omission.
_Avoid_: pip format (ambiguous with Version Scheme, which is also sometimes called a format)

**Considered Ecosystems**:
The set of Ecosystems the bot is permitted to examine for a run, as declared by the operator; all Ecosystems by default.
It is an allowlist independent of Dependency File presence: an Ecosystem produces a section of the Dependency Report only when it is *Considered* (in the allowlist, or all by default), *active* (its Dependency File present at the ref - see Dependency File), and not displaced by a higher-precedence Ecosystem (see Ecosystem Precedence, below).
The restriction is permanent for the run, not a tie-breaker consulted only on conflict: an excluded Ecosystem is ignored at every ref, even where no other Dependency File competes with it (see `docs/adr/0005-ecosystem-allowlist.md`).
A Considered Ecosystem whose Dependency File is absent is not an error — it simply contributes nothing, exactly as when no allowlist is set.
_Avoid_: enabled/selected ecosystems, ecosystem filter (use "Considered" as the canonical adjective)

**Ecosystem Precedence**:
When one Ecosystem's Dependency File is derived from another Ecosystem's, the derived one wins: it is active and the other is not, at any ref where both would otherwise be active.
uv is the first case: `uv.lock` is a resolved lock of the same `pyproject.toml` pip's Requirements Format would otherwise read, so `uv.lock` present at a ref makes pip inactive there entirely, whichever Requirements Format it would have read (see `docs/adr/0012-ecosystem-precedence.md`).
It is checked per ref, like every other Ecosystem's activity (see Dependency File), and only applies when the higher-precedence Ecosystem is itself both Considered and active there — excluding it from the Considered Ecosystems is what lets an operator recover the displaced Ecosystem's own reading.
A future Poetry or PDM Ecosystem will take precedence over pip the same way, for the same reason: each pairs its own Lockfile with the same `pyproject.toml` pip would otherwise read declared constraints from.
_Avoid_: conflict (a Lockfile conflict like two JavaScript Lockfiles is refused outright and fails the run; here one side simply loses, silently and without error)

**Source**:
The new side of a comparison - what is measured against the base (the merge-base of the target branch).
In a Change Request it is the Change Request's current commit.
In a Local Comparison it is, by default, the on-disk working tree (including uncommitted changes), or a chosen git ref instead.
It mirrors the source branch of a GitLab Merge Request (the branch being merged in).
_Avoid_: head, new version

**Local Comparison**:
Running the bot outside a Change Request to compute a Dependency Report between a base branch and the Source and print it to the terminal, instead of posting a Bot Comment on a Forge.
A developer uses it to preview the dependency changes a Change Request would report, before opening one.
The base branch is used literally (a local branch, tag, or SHA), not resolved through a remote as it is in a Change Request context.
_Avoid_: dry run

**Dependency Change**:
An addition, removal, or update of a package between the merge-base of the Change Request's target branch and the Change Request's current commit, computed from one Ecosystem's Dependency File.
_Avoid_: diff, delta

**Reference Change**:
A Dependency Change where a package's version label is unchanged (typical of Composer `dev-*` branch aliases, a JavaScript git dependency pinned to a branch, a pip requirement pointing at a git URL, or a uv git-sourced dependency) but the resolved commit/identifier behind it differs (Composer's `source.reference`; a JavaScript git dependency's resolved commit; the ref a pip VCS requirement's URL ends in; the commit uv.lock's git source URL ends in).
Treated as an update even though the version label itself didn't change.
The concept applies uniformly across every Ecosystem, but is only actually implemented for Composer, npm, pip, uv, and Yarn so far — pnpm's git-dependency resolution format isn't handled yet, so a pnpm git dependency's Reference is always empty.
_Avoid_: commit change

**Dependency Report**:
The structured content the bot posts: one section per active Ecosystem, each broken down into Production / Development dependencies (or a single undifferentiated Dependencies group — see below), each listing its Dependency Changes sorted alphabetically by package name.
The sort is a single alphabetical ordering across every kind of change, not a grouping by kind: the rendered table states what happened to each package in a column of its own, so a reader looks a package up by name rather than by what happened to it.

**Version Scheme**:
The specification an Ecosystem's version labels are written against, and therefore the rules by which two of them are ordered: Semantic Versioning for Composer, npm, pnpm and Yarn; PEP 440 for pip and uv.
It belongs to the Ecosystem, not to the label: the bot always knows which Ecosystem it read a label from, so it orders that label under the specification the label was actually written to rather than under whichever set of rules happens to accept it.
The distinction is not cosmetic - the two schemes disagree on shapes that are ordinary in Python, such as `1.0rc1`, `1.0.post1`, `1!2.0`, and any version with four or more release segments, none of which Semantic Versioning can order at all.
A future Python Ecosystem (Poetry, PDM) would declare PEP 440 too.
_Avoid_: versioning, version format

**Change Direction**:
Which way a package's version moved in an update, reported as an upgrade or a downgrade.
It refines a Dependency Change of type Updated and exists only for presentation — it is not a fourth kind of change alongside addition, removal, and update.
A direction is reported only when both version labels can actually be ordered under the Ecosystem's Version Scheme, which excludes Composer `dev-*` aliases, `1.0.x-dev` suffixes, git dependencies, pnpm's `workspace:*`, and every pip requirement that is not an exact `==` pin; and it is equally absent from a Reference Change, where the version label is identical on both sides and only the resolved commit moved.
In all those cases the bot reports an undifferentiated change rather than guessing a direction (see `docs/adr/0007-semver-comparison-dependency.md` and `docs/adr/0010-pep440-comparison-dependency.md`).
_Avoid_: bump, version delta

**Production dependencies** / **Development dependencies**:
Within an Ecosystem's section of a Dependency Report, the two groups most Ecosystems' Dependency Files distinguish (Composer's `packages`/`packages-dev`; npm's and pnpm's per-package `dev` flag).
Both include direct and transitive packages — the report is not filtered to direct requirements only.
Three cases report a single undifferentiated **Dependencies** group instead of this split:
Yarn's Lockfile (`yarn.lock`, both Classic and Berry) carries no such distinction at all — that information lives only in `package.json`, which the bot does not cross-reference.
pnpm's Lockfile (`pnpm-lock.yaml`) distinguishes them in lockfileVersion 5.x and 6.0 (a per-package `dev` flag, same as npm), but that flag was dropped entirely in lockfileVersion 9.0 — the distinction there lives only per-workspace-importer, which the bot does not walk — so which grouping a pnpm section uses depends on the lockfileVersion of the Lockfile that was actually read, not on the Ecosystem alone.
pip's Requirements File carries no distinction of its own when the Requirements Format is `requirements.txt`: the split then comes from a *second* file, so a pip section reports the two groups when the operator names that file (`--pip-dev-requirements-path`) and one undifferentiated group when they don't - the one case where the grouping follows the run's configuration rather than the file's contents.
When the Requirements Format is `pyproject.toml`, the file supplies the split itself: `[project.dependencies]` is Production, every group in `[dependency-groups]` flattened together is Development, and `--pip-dev-requirements-path` is a configuration error rather than a second lever on top of it (see `docs/adr/0011-pyproject-toml-requirements-format.md`).
uv's Lockfile (`uv.lock`) carries no per-package `dev` flag either, but unlike Yarn and pnpm 9.0 it is never Combined: the split is computed by walking the file's own dependency graph, a third mechanism alongside a field read directly off the file and a second file the operator names. Production is every package reachable from the repository's own local packages (the root project, and any workspace member) through their declared dependencies; Development is everything additionally reachable through those same local packages' `dev-dependencies` groups (every group flattened together, the same treatment pip's `pyproject.toml` gives `[dependency-groups]`) that isn't already Production - a package reachable both ways is Production. This is the one place in the bot where a dependency graph is actually walked, rather than read off a flag or composed from a second file (see `docs/adr/0013-uv-lockfile-ecosystem.md`).

**Report Destination**:
Where the Dependency Report lands on a Change Request: the Bot Comment or the Description Region.
Exactly one is in effect for a run, as declared by the operator; the two are never used at once, since the same report published twice is content a reader has to reconcile with itself.
The bot maintains the report at the destination in effect and removes it from the other one, so a Change Request never carries two reports that can drift apart (see `docs/adr/0008-report-destination.md`).
_Avoid_: report target ("target" already names the branch a Change Request merges into), output mode

**Report Fold**:
The outermost level of a Dependency Report that starts collapsed when a reader first sees it, as declared by the operator.
Three positions on one axis, from innermost outwards: Development dependencies (the default), the Ecosystem section, or no fold at all.
Folding at the Ecosystem level shuts each section but leaves its groups open inside, so one click restores the whole section rather than revealing a second layer of shut headers.
It is presentation only: it never changes which Dependency Changes a report contains, and has no effect on a Local Comparison, whose terminal output has nothing to click and always prints in full.
It does not vary by Report Destination either - the same body is published wherever the report lands, which is what keeps a Local Comparison a faithful preview of it.
_Avoid_: collapse level, expansion mode

**Bot Comment**:
One of the two Report Destinations, and the default: the single comment the bot maintains on a Change Request, identified by a hidden marker and updated in place on every pipeline run instead of being duplicated.
Implemented as a plain GitLab Note (never a resolvable Discussion) or a GitHub issue comment, depending on the Forge.
The bot authored its entire body and is free to rewrite or delete all of it.
_Avoid_: Bot Note (superseded now that the bot supports more than one Forge), note, discussion (as a synonym for this concept)

**Description Region**:
The other Report Destination: a delimited region of a Change Request's description (a GitLab Merge Request description, a GitHub Pull Request body) holding the Dependency Report.
Unlike a Bot Comment it lives inside a document the bot does not own, since the author writes the rest of it, so the bot only ever reads, writes, or removes what lies strictly between its opening and closing markers.
It is placed at the end of the description when first inserted, and from then on updated wherever the author has since moved it: the end is where it starts out, not a position reimposed on every run.
A description carrying an opening marker with no closing one has been hand-edited into a shape the bot cannot delimit, and fails the run rather than being guessed at, since every guess about where the region ends risks deleting text a human wrote.
_Avoid_: description block, managed region (neither says both that it is delimited and where it lives)
