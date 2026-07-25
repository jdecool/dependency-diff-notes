---
status: accepted
---

# Report pip requirements as declared constraints

Adding Python support means reading `requirements.txt`, which breaks an assumption every Ecosystem before it satisfied.
CONTEXT.md defined a Lockfile as the file recording a project's *exact resolved* dependency state, and `composer.lock`, `package-lock.json`, `yarn.lock` and `pnpm-lock.yaml` all do exactly that: one resolved version per package.
A requirements file does not.
It records what a project *declares*: `requests==2.31.0` names a version, but `requests>=2.0,<3`, `celery~=5.3.0` and a bare `urllib3` name only a constraint the resolved version must satisfy, and the resolution itself lives nowhere in the repository.

The glossary now carries that distinction rather than papering over it.
**Dependency File** is the genus - the file an Ecosystem's dependency state is read from - with two species: a **Lockfile**, which records resolved versions, and a **Requirements File**, which records declared constraints.
Widening "Lockfile" to swallow a file that breaks its defining property would have cost the reader the one sentence that explains why a pip section behaves differently from every other one.

## What a pip row says

The `Version` column holds whatever the file says, with one exception: an exact `==` pin loses its operator, so `Django==4.2.11` becomes `4.2.11`.
That is what lets the Version Scheme order it and report an upgrade or a downgrade.
Everything else is kept verbatim and reported as an undifferentiated change, which is the treatment Composer's `dev-*` aliases and pnpm's `workspace:*` already get.

Two alternatives were rejected:

- **Report only `==` pins, skip the rest.** This preserves the Lockfile definition but lies: a Change Request loosening `requests==2.0` to `requests>=2.0` would render as a *removal*.
- **Fail on any non-pinned file.** Strictly honest, and consistent with how the bot refuses to guess between conflicting JavaScript Lockfiles, but it rejects the majority of real requirements files outright rather than reporting most of them well.

The cost we accept is that the `Version` column mixes two kinds of thing.
`4.2.11` and `>=4.0,<5` can sit in adjacent rows, and nothing in the table tells a reader which is a resolved version and which is a constraint.
We prefer that to either lying about a change or refusing to report one: the file itself is ambiguous, and inventing a resolution the bot cannot see would be worse than showing the ambiguity.

## Production and development

A requirements file records no production/development distinction at all; the convention is a second file, and there is no standard name for it (`requirements-dev.txt`, `dev-requirements.txt`, `requirements/dev.txt`, `requirements-test.txt` are all in use).

`--pip-dev-requirements-path` therefore has **no default**.
Unset, a pip section reports one undifferentiated Dependencies group, as Yarn's and pnpm 9.0's sections already do.
Set, it reports the Production/Development split.

Defaulting it to `requirements-dev.txt` was rejected: guessing wrong does not merely lose a label, it asserts one.
A project using `dev-requirements.txt` would get a "Production dependencies" heading over a file that may well contain `pytest`.
Naming the second file is a statement only the operator can make, so we require them to make it.

This makes pip the only Ecosystem whose grouping follows the run's configuration rather than the file's contents.
That is a real inconsistency, but it is the honest one: the alternative is a grouping that claims a distinction the file never recorded.

## Include directives

`-r other.txt` and `-c constraints.txt` are not followed.

Following them would make a Dependency File a file *tree* rather than a file, which the parser cannot read on its own: it would need the git ref or working tree it is being parsed out of, so `Parse(data []byte)` would become `load(read fileReader, path string)` and all four existing parsers would need adapters, plus cycle detection and rules for `../` paths escaping the repository.
Keeping `Parse` a pure function over one file's bytes matches every other parser and the repository's own "pure functions when possible" rule.

It also gives the better report for the layout that motivates includes in the first place.
A development file conventionally opens with `-r requirements.txt`; not following it means the Development group holds the genuinely development-only packages, rather than repeating every production package in both groups.

An operator with a layered `requirements/` directory can point `--pip-requirements-path` at the file they actually care about.
Should that prove insufficient, following includes is strictly additive: it can only change the reading of a file that already contains an include directive.

## Package identity

Two decisions widen what counts as a package's name, both for the same reason: a requirements file can carry two lines that are the same package by one reading and different packages by another, and collapsing them onto one name silently drops a line.

- **Extras are part of the name.** `celery[redis]` installs more than `celery`, both may legitimately appear in the same file, and `celery[redis]` becoming `celery[redis,auth]` is a real change. Extras are lowercased and sorted, so a reordering alone is not reported.
- **Environment markers are part of the name.** `pip-compile` targeting a range of Python versions routinely emits the same package twice under different markers and different versions. A marker also decides whether a package installs at all, so a marker change is a change.

Both make the name column wider and, for an extras or marker change, report a removal plus an addition rather than one update row.
We accept that: a visible removal-and-addition pair is recoverable by a reader, a silently dropped line is not.

Names are otherwise reduced to their PEP 503 canonical form - lowercased, with runs of `-`, `_` and `.` collapsed to a single `-`.
Without it, a Change Request that merely respells `Zope.Interface` as `zope-interface` would report a removal and an addition instead of nothing at all.
The canonical name is also what the report displays, which is what makes the PyPI project link constructible without asking PyPI anything.
