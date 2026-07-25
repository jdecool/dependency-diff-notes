package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jdecool/dependency-diff-notes/internal/composerlock"
	"github.com/jdecool/dependency-diff-notes/internal/config"
	"github.com/jdecool/dependency-diff-notes/internal/dependencydiff"
	"github.com/jdecool/dependency-diff-notes/internal/forge"
	"github.com/jdecool/dependency-diff-notes/internal/github"
	"github.com/jdecool/dependency-diff-notes/internal/gitlab"
	"github.com/jdecool/dependency-diff-notes/internal/gitref"
	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
	"github.com/jdecool/dependency-diff-notes/internal/npmlock"
	"github.com/jdecool/dependency-diff-notes/internal/pipreq"
	"github.com/jdecool/dependency-diff-notes/internal/pnpmlock"
	"github.com/jdecool/dependency-diff-notes/internal/report"
	"github.com/jdecool/dependency-diff-notes/internal/uvlock"
	"github.com/jdecool/dependency-diff-notes/internal/yarnlock"
)

// banner is the ASCII-art title printed on startup. The art embeds a
// backtick (in the `_` sequence on the third line), so the raw string
// literal is broken with a concatenated "`" to include it.
const banner = `
 ____                            _
|  _ \  ___ _ __   ___ _ __   __| | ___ _ __   ___ _   _
| | | |/ _ \ '_ \ / _ \ '_ \ / _` + "`" + `|/ _ \ '_ \ / __| | | |
| |_| |  __/ |_) |  __/ | | | (_| |  __/ | | | (__| |_| |
|____/ \___| .__/ \___|_| |_|\__,_|\___|_| |_|\___|\__, |
           |_|                                     |___/
   ____  _  __  __   _   _       _
  |  _ \(_)/ _|/ _| | \ | | ___ | |_ ___  ___
  | | | | | |_| |_  |  \| |/ _ \| __/ _ \/ __|
  | |_| | |  _|  _| | |\  | (_) | ||  __/\__ \
  |____/|_|_| |_|   |_| \_|\___/ \__\___||___/

`

func main() {
	fmt.Fprint(os.Stderr, banner)
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run loads the bot's configuration and dispatches to one of the two run
// modes, returning an error instead of calling os.Exit directly so it stays
// testable. All human-facing output is written to out.
//
// The mode is auto-detected, never selected by a subcommand or flag:
//   - In a Change Request context (a Change Request IID resolved), it computes
//     the Dependency Report between the Change Request's target branch and its
//     current commit and publishes it at the configured Report Destination
//     (see CONTEXT.md).
//   - Otherwise, if a base branch was given (--target-branch), it runs a Local
//     Comparison (see CONTEXT.md): it computes the same Dependency Report
//     between that branch and the Source, and prints it to out instead of
//     posting anywhere.
//   - Otherwise there is nothing to do.
func run(args []string, out io.Writer) error {
	cfg, err := config.Load(args)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	switch {
	case cfg.InChangeRequestContext:
		diff, err := computeDiff(cfg, out)
		if err != nil {
			return err
		}
		return publishReport(context.Background(), cfg, diff, out)

	case cfg.TargetBranch != "":
		diff, err := computeDiff(cfg, out)
		if err != nil {
			return err
		}
		fmt.Fprint(out, report.RenderText(diff))
		return nil

	default:
		fmt.Fprintln(out, "not running in a change request pipeline; pass --target-branch to compare locally")
		return nil
	}
}

// ecosystemSpec pairs one Ecosystem with how to locate and parse its
// Dependency File for this run.
type ecosystemSpec struct {
	ecosystem lockfile.Ecosystem
	lockPath  string
	parse     func([]byte) (lockfile.Lock, error)
	// jsFamily marks Ecosystems whose Lockfiles are mutually exclusive
	// (see CONTEXT.md: Lockfile) — a project uses at most one JavaScript
	// package manager at a time, so more than one of these Lockfiles
	// present at the same ref is a conflict, not a legitimate
	// multi-Ecosystem Change Request the way Composer + npm is.
	jsFamily bool
	// devPath is a second Dependency File holding this Ecosystem's
	// development dependencies, for the one Ecosystem whose file records no
	// production/development distinction of its own: pip splits the two
	// across two requirements files or not at all (see CONTEXT.md:
	// Requirements File). Empty everywhere else, and empty for pip too
	// unless the operator names the file.
	devPath string
	// lockAt overrides lockPath/parse/devPath when set, for pip: its
	// Dependency File can be either of two Requirements Formats
	// (requirements.txt or pyproject.toml, see CONTEXT.md), which lockPath
	// alone cannot name and whose resolution can differ per endpoint under
	// auto-detection (see pipLockAt). nil for every other Ecosystem.
	lockAt func(fileReader) (lockfile.Lock, error)
}

// ecosystemSpecs returns the spec for every Ecosystem the bot knows how to
// read (see CONTEXT.md), bound to cfg's configured (or default) Lockfile path
// for each, restricted to the Considered Ecosystems (see CONTEXT.md): when the
// operator declares an allowlist, the excluded Ecosystems are dropped for the
// whole run, which is also what defuses the JavaScript Lockfile conflict when
// the allowlist keeps at most one JavaScript Ecosystem.
func ecosystemSpecs(cfg config.Config) []ecosystemSpec {
	all := []ecosystemSpec{
		{ecosystem: lockfile.Composer, lockPath: cfg.ComposerLockPath, parse: composerlock.Parse},
		{ecosystem: lockfile.NPM, lockPath: cfg.NPMLockPath, parse: npmlock.Parse, jsFamily: true},
		{ecosystem: lockfile.Pip, lockAt: pipLockAt(cfg)},
		{ecosystem: lockfile.Pnpm, lockPath: cfg.PnpmLockPath, parse: pnpmlock.Parse, jsFamily: true},
		{ecosystem: lockfile.Uv, lockPath: cfg.UvLockPath, parse: uvlock.Parse},
		{ecosystem: lockfile.Yarn, lockPath: cfg.YarnLockPath, parse: yarnlock.Parse, jsFamily: true},
	}

	var specs []ecosystemSpec
	for _, spec := range all {
		if cfg.ConsidersEcosystem(spec.ecosystem) {
			specs = append(specs, spec)
		}
	}

	return specs
}

// fileReader reads a repository-relative path from one side of a comparison,
// returning an error wrapping gitref.ErrFileNotFound when the path is absent
// there. Its two implementations read from a git ref (refReader) or from the
// on-disk working tree (workTreeReader).
type fileReader func(path string) ([]byte, error)

// endpoint is one side of the Dependency Report comparison: a way to read a
// Lockfile there, plus a human-readable label used in error messages.
type endpoint struct {
	read  fileReader
	label string
}

// refReader reads paths as they existed at ref within the repository rooted
// at repoDir (via git show).
func refReader(repoDir, ref string) fileReader {
	return func(path string) ([]byte, error) {
		return gitref.FileAtRef(repoDir, ref, path)
	}
}

// workTreeReader reads paths from the on-disk working tree rooted at repoDir,
// including uncommitted changes. A missing file is reported as
// gitref.ErrFileNotFound so callers can treat both endpoints uniformly.
func workTreeReader(repoDir string) fileReader {
	return func(path string) ([]byte, error) {
		data, err := os.ReadFile(filepath.Join(repoDir, path))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, gitref.ErrFileNotFound
			}
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		return data, nil
	}
}

// resolveEndpoints determines the base and head endpoints of the comparison
// from cfg, resolving the merge-base once.
//
// The base is always the merge-base of the target branch and the head
// revision. In a Change Request context the target branch is taken as
// "origin/<branch>" (CI checkouts have the remote-tracking ref, not
// necessarily a local branch); in a Local Comparison it is used literally, so
// a local branch, tag, or SHA all work (see CONTEXT.md, and
// docs/adr/0006-local-comparison-mode.md).
//
// The head is HEAD in a Change Request context. In a Local Comparison it is
// the Source: the on-disk working tree by default (cfg.Source == ""), or the
// given ref otherwise.
func resolveEndpoints(cfg config.Config) (base, head endpoint, err error) {
	headRev := "HEAD"
	if cfg.Source != "" {
		headRev = cfg.Source
	}

	targetBranch := cfg.TargetBranch
	if cfg.InChangeRequestContext {
		targetBranch = "origin/" + cfg.TargetBranch
	}

	baseRef, err := gitref.MergeBase(cfg.RepoDir, targetBranch, headRev)
	if err != nil {
		return endpoint{}, endpoint{}, fmt.Errorf(
			"resolve merge base of %q and %q (ensure %q is fetched, e.g. via git fetch): %w",
			targetBranch, headRev, targetBranch, err)
	}

	base = endpoint{
		read:  refReader(cfg.RepoDir, baseRef),
		label: fmt.Sprintf("merge base %q", baseRef),
	}

	if !cfg.InChangeRequestContext && cfg.Source == "" {
		head = endpoint{read: workTreeReader(cfg.RepoDir), label: "working tree"}
	} else {
		head = endpoint{read: refReader(cfg.RepoDir, headRev), label: headRev}
	}

	return base, head, nil
}

// computeDiff returns the Dependency Report: the Dependency Changes for every
// Ecosystem the bot knows how to read (see ecosystemSpecs), computed between
// the base and head endpoints resolved from cfg. Human-facing notes about how
// the report was assembled (see lockForEndpoint) are written to out.
func computeDiff(cfg config.Config, out io.Writer) (dependencydiff.Report, error) {
	base, head, err := resolveEndpoints(cfg)
	if err != nil {
		return dependencydiff.Report{}, err
	}

	specs := ecosystemSpecs(cfg)

	for _, ep := range []endpoint{base, head} {
		if err := checkJSFamilyConflict(ep, specs); err != nil {
			return dependencydiff.Report{}, err
		}
	}

	var report dependencydiff.Report

	for _, spec := range specs {
		baseLock, err := lockForEndpoint(base, spec, cfg, out)
		if err != nil {
			return dependencydiff.Report{}, fmt.Errorf("%s: %w", base.label, err)
		}

		headLock, err := lockForEndpoint(head, spec, cfg, out)
		if err != nil {
			return dependencydiff.Report{}, fmt.Errorf("%s: %w", head.label, err)
		}

		report.Sections = append(report.Sections, dependencydiff.Diff(spec.ecosystem, baseLock, headLock))
	}

	return report, nil
}

// lockForEndpoint reads spec's Lock at ep, applying Ecosystem Precedence (see
// CONTEXT.md) first: when spec is pip and uv.lock is present at ep, pip is
// inactive there regardless of which Requirements Format it would otherwise
// have read, and a note is written to out explaining why. Every other spec is
// unaffected and falls straight through to lockFor.
func lockForEndpoint(ep endpoint, spec ecosystemSpec, cfg config.Config, out io.Writer) (lockfile.Lock, error) {
	if spec.ecosystem == lockfile.Pip && cfg.ConsidersEcosystem(lockfile.Uv) {
		present, err := filePresent(ep.read, cfg.UvLockPath)
		if err != nil {
			return lockfile.Lock{}, err
		}
		if present {
			fmt.Fprintf(out, "%s present at %s: the pip Ecosystem is inactive there (see CONTEXT.md: Ecosystem Precedence)\n", cfg.UvLockPath, ep.label)
			return lockfile.Lock{}, nil
		}
	}

	return lockFor(ep.read, spec)
}

// checkJSFamilyConflict returns an error if more than one jsFamily
// Ecosystem's Lockfile exists at the endpoint (see CONTEXT.md: Lockfile) —
// e.g. both package-lock.json and pnpm-lock.yaml present at once. The bot
// refuses to guess which package manager is actually in use rather than
// silently reporting both or picking one. This check runs per endpoint
// (independently for the merge-base and the head), not across the two: a
// migration from one JavaScript package manager to another is not a conflict,
// since the two Lockfiles never coexist at the same endpoint.
func checkJSFamilyConflict(ep endpoint, specs []ecosystemSpec) error {
	var present []string

	for _, spec := range specs {
		if !spec.jsFamily {
			continue
		}

		if _, err := ep.read(spec.lockPath); err != nil {
			if errors.Is(err, gitref.ErrFileNotFound) {
				continue
			}
			return fmt.Errorf("check %s at %s: %w", spec.lockPath, ep.label, err)
		}

		present = append(present, fmt.Sprintf("%s (%s)", spec.lockPath, spec.ecosystem))
	}

	if len(present) > 1 {
		return fmt.Errorf(
			"conflicting JavaScript Lockfiles at %s: %s — a project uses at most one JavaScript package manager at a time",
			ep.label, strings.Join(present, ", "))
	}

	return nil
}

// lockFor reads spec's Ecosystem at one endpoint, reading the second
// Dependency File as well when the spec has one.
//
// Composing the two files is done here rather than in the parser because a
// requirements file cannot tell which of the two roles it is being read for -
// the distinction is the operator's declaration, not something in the file. A
// spec with no devPath yields the parser's own result unchanged, which for pip
// reading requirements.txt is the single undifferentiated group.
//
// pip's spec carries lockAt instead of lockPath/parse/devPath, since which
// Requirements Format applies can differ per endpoint (see pipLockAt).
func lockFor(read fileReader, spec ecosystemSpec) (lockfile.Lock, error) {
	if spec.lockAt != nil {
		return spec.lockAt(read)
	}

	return composedLock(read, spec.lockPath, spec.devPath, spec.parse)
}

// composedLock reads and parses lockPath, composing devPath's parse as well
// when devPath is set. Factored out of lockFor so pip's requirements.txt
// branch (see pipLockAt) can reuse the same devPath composition the generic
// path uses for every other Ecosystem.
func composedLock(read fileReader, lockPath, devPath string, parse func([]byte) (lockfile.Lock, error)) (lockfile.Lock, error) {
	production, err := lockAt(read, lockPath, parse)
	if err != nil {
		return lockfile.Lock{}, err
	}

	if devPath == "" {
		return production, nil
	}

	development, err := lockAt(read, devPath, parse)
	if err != nil {
		return lockfile.Lock{}, err
	}

	return pipreq.Compose(production, development), nil
}

// pipLockAt returns the lockAt function for pip's ecosystemSpec: unlike every
// other Ecosystem, pip's Dependency File can be either of two Requirements
// Formats (see CONTEXT.md), so locating and parsing it needs cfg's
// configuration rather than one fixed path and parser.
func pipLockAt(cfg config.Config) func(fileReader) (lockfile.Lock, error) {
	return func(read fileReader) (lockfile.Lock, error) {
		switch cfg.PipRequirementsFormat {
		case config.PipRequirementsFormatRequirements:
			return pipRequirementsLockAt(read, cfg)
		case config.PipRequirementsFormatPyproject:
			return pipPyprojectLockAt(read, cfg)
		default:
			return pipAutoLockAt(read, cfg)
		}
	}
}

// pipRequirementsLockAt reads and parses requirements.txt, composing
// --pip-dev-requirements-path when the operator named one — the one
// Requirements Format that needs a second file to report the
// Production/Development split at all (see CONTEXT.md: Requirements File).
func pipRequirementsLockAt(read fileReader, cfg config.Config) (lockfile.Lock, error) {
	return composedLock(read, cfg.PipRequirementsPath, cfg.PipDevRequirementsPath, pipreq.Parse)
}

// pipAutoLockAt resolves pip's Requirements Format at one endpoint by
// checking which of requirements.txt and pyproject.toml is actually present
// there (see CONTEXT.md: Requirements Format). The two coexisting at the same
// ref is a conflict the bot refuses to guess about, the same as two
// JavaScript Lockfiles at the same ref (see checkJSFamilyConflict) — resolved
// by --pip-requirements-format, which this function is not reached at all
// when set (see pipLockAt).
func pipAutoLockAt(read fileReader, cfg config.Config) (lockfile.Lock, error) {
	requirementsPresent, err := filePresent(read, cfg.PipRequirementsPath)
	if err != nil {
		return lockfile.Lock{}, err
	}

	pyprojectPresent, err := filePresent(read, cfg.PipPyprojectPath)
	if err != nil {
		return lockfile.Lock{}, err
	}

	switch {
	case requirementsPresent && pyprojectPresent:
		return lockfile.Lock{}, fmt.Errorf(
			"conflicting pip Requirements Formats: both %s and %s are present — set --pip-requirements-format to say which one is authoritative",
			cfg.PipRequirementsPath, cfg.PipPyprojectPath)
	case requirementsPresent:
		return pipRequirementsLockAt(read, cfg)
	case pyprojectPresent:
		return pipPyprojectLockAt(read, cfg)
	default:
		return lockfile.Lock{}, nil
	}
}

// pipPyprojectLockAt reads and parses pyproject.toml, rejecting
// --pip-dev-requirements-path: pyproject.toml supplies its own
// Production/Development split via [dependency-groups], so a second file
// naming the split has no meaning once pyproject.toml is the Requirements
// Format actually in effect — explicitly forced or arrived at here by
// auto-detection, the error is the same either way (see CONTEXT.md:
// Requirements Format, docs/adr/0011-pyproject-toml-requirements-format.md).
func pipPyprojectLockAt(read fileReader, cfg config.Config) (lockfile.Lock, error) {
	if cfg.PipDevRequirementsPath != "" {
		return lockfile.Lock{}, fmt.Errorf(
			"pip-dev-requirements-path is not valid when pip reads pyproject.toml (%s): pyproject.toml supplies its own Production/Development split via [dependency-groups]",
			cfg.PipPyprojectPath)
	}

	return lockAt(read, cfg.PipPyprojectPath, pipreq.ParsePyproject)
}

// filePresent reports whether path exists at the endpoint read reads from,
// treating gitref.ErrFileNotFound as absence and any other error as a hard
// failure.
func filePresent(read fileReader, path string) (bool, error) {
	if _, err := read(path); err != nil {
		if errors.Is(err, gitref.ErrFileNotFound) {
			return false, nil
		}
		return false, err
	}

	return true, nil
}

// lockAt reads and parses a Dependency File using read (one endpoint's fileReader)
// and parse. A missing file is treated as an empty Lock rather than an error:
// a Lockfile legitimately may not exist yet on one side (e.g. a project just
// adopting an Ecosystem, or one dropping it entirely). Any other read error,
// or a parse failure on a file that does exist, is a hard failure.
func lockAt(read fileReader, path string, parse func([]byte) (lockfile.Lock, error)) (lockfile.Lock, error) {
	data, err := read(path)
	if err != nil {
		if errors.Is(err, gitref.ErrFileNotFound) {
			return lockfile.Lock{}, nil
		}
		return lockfile.Lock{}, err
	}

	lock, err := parse(data)
	if err != nil {
		return lockfile.Lock{}, fmt.Errorf("parse %s: %w", path, err)
	}

	return lock, nil
}

// newForgeClient builds the forge.Client for cfg's detected Forge, bound to
// the Change Request identified in cfg.
func newForgeClient(cfg config.Config) forge.Client {
	switch cfg.Forge {
	case config.GitHub:
		return github.NewClient(cfg.Token, cfg.ProjectID, cfg.ChangeRequestIID, nil)
	default:
		return gitlab.NewClient(cfg.GitLabServerURL, cfg.Token, cfg.ProjectID, cfg.ChangeRequestIID, nil)
	}
}

// publishReport publishes diff at the Report Destination in effect for this
// run and removes it from the other one, writing a one-line summary of each
// action taken to out.
//
// Both destinations are read on every run, whichever is configured: keeping
// the unused one clean is what stops a Change Request from carrying a frozen
// report next to a live one after an operator switches the option (see
// docs/adr/0008-report-destination.md).
func publishReport(ctx context.Context, cfg config.Config, diff dependencydiff.Report, out io.Writer) error {
	client := newForgeClient(cfg)
	body := report.Render(diff, cfg.ReportFold)

	comments, err := client.ListComments(ctx)
	if err != nil {
		return fmt.Errorf("list comments: %w", err)
	}
	existingComment, commentFound := findBotComment(comments)

	description, err := client.Description(ctx)
	if err != nil {
		return fmt.Errorf("get change request description: %w", err)
	}

	if cfg.ReportDestination == config.DestinationDescription {
		if err := syncDescription(ctx, client, description, body, diff.IsEmpty(), out); err != nil {
			return err
		}

		return clearComment(ctx, client, existingComment, commentFound, out)
	}

	if err := syncComment(ctx, client, existingComment, commentFound, body, diff.IsEmpty(), out); err != nil {
		return err
	}

	return clearDescription(ctx, client, description, out)
}

// syncComment brings the Bot Comment in line with body, per decideAction.
func syncComment(ctx context.Context, client forge.Client, existing forge.Comment, found bool, body string, diffIsEmpty bool, out io.Writer) error {
	switch decideAction(found, diffIsEmpty, found && existing.Body == body) {
	case createAction:
		if _, err := client.CreateComment(ctx, body); err != nil {
			return fmt.Errorf("create comment: %w", err)
		}
		fmt.Fprintln(out, "created the Bot Comment with the detected dependency changes")

	case updateAction:
		if err := client.UpdateComment(ctx, existing.ID, body); err != nil {
			return fmt.Errorf("update comment: %w", err)
		}
		fmt.Fprintln(out, "updated the Bot Comment with the current dependency changes")

	case noAction:
		fmt.Fprintln(out, "the Bot Comment is already up to date")
	}

	return nil
}

// syncDescription brings the Description Region in line with body, per
// decideAction.
//
// Creating and updating are the same API call here — the whole description is
// written back either way — but they stay distinct decisions, because whether
// the region already exists is exactly what decides that an empty report is
// left unsaid rather than announced.
func syncDescription(ctx context.Context, client forge.Client, description, body string, diffIsEmpty bool, out io.Writer) error {
	next, err := report.SpliceRegion(description, body)
	if err != nil {
		return fmt.Errorf("update change request description: %w", err)
	}

	found := report.HasMarker(description)

	action := decideAction(found, diffIsEmpty, next == description)
	if action == noAction {
		fmt.Fprintln(out, "the change request description is already up to date")
		return nil
	}

	if err := client.UpdateDescription(ctx, next); err != nil {
		return fmt.Errorf("update change request description: %w", err)
	}

	if action == createAction {
		fmt.Fprintln(out, "added the detected dependency changes to the change request description")
	} else {
		fmt.Fprintln(out, "updated the current dependency changes in the change request description")
	}

	return nil
}

// clearComment deletes a Bot Comment left over from a run configured for the
// other Report Destination.
func clearComment(ctx context.Context, client forge.Client, existing forge.Comment, found bool, out io.Writer) error {
	if !found {
		return nil
	}

	if err := client.DeleteComment(ctx, existing.ID); err != nil {
		return fmt.Errorf("delete stale comment: %w", err)
	}

	fmt.Fprintln(out, "deleted the Bot Comment: the report now lives in the change request description")

	return nil
}

// clearDescription strips a Description Region left over from a run
// configured for the other Report Destination.
func clearDescription(ctx context.Context, client forge.Client, description string, out io.Writer) error {
	next, err := report.RemoveRegion(description)
	if err != nil {
		return fmt.Errorf("clean up change request description: %w", err)
	}

	if next == description {
		return nil
	}

	if err := client.UpdateDescription(ctx, next); err != nil {
		return fmt.Errorf("clean up change request description: %w", err)
	}

	fmt.Fprintln(out, "removed the report from the change request description: it now lives in the Bot Comment")

	return nil
}

// findBotComment returns the first comment among comments identified as the
// bot's existing Bot Comment (see CONTEXT.md: the single comment the bot
// maintains, identified by a hidden marker), and whether one was found.
func findBotComment(comments []forge.Comment) (forge.Comment, bool) {
	for _, c := range comments {
		if report.HasMarker(c.Body) {
			return c, true
		}
	}

	return forge.Comment{}, false
}

// reportAction is the action to take at the Report Destination in effect for
// a single run.
type reportAction int

const (
	noAction reportAction = iota
	createAction
	updateAction
)

// decideAction decides what to publish at the Report Destination in effect,
// given whether the bot's content is already there (present), whether the
// current Dependency Report is empty, and whether publishing would produce
// exactly what is already published (unchanged).
//
// The rules are the same for a Bot Comment and a Description Region, so they
// are stated once here and applied by both callers:
//   - nothing published yet, empty diff: there was never anything to report,
//     so stay silent rather than add noise.
//   - nothing published yet, non-empty diff: publish it.
//   - already published and identical: write nothing. Every write is an entry
//     in the Change Request's activity feed and, on a description, a chance to
//     overwrite an edit the author made in the meantime.
//   - already published and different, empty diff included: keep it in sync,
//     including saying "no changes" once a previously reported change was
//     reverted.
func decideAction(present, diffIsEmpty, unchanged bool) reportAction {
	switch {
	case present && unchanged:
		return noAction
	case present:
		return updateAction
	case diffIsEmpty:
		return noAction
	default:
		return createAction
	}
}
