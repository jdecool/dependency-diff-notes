// Package config resolves the bot's configuration from CLI flags and the
// active Forge's predefined CI environment variables for a single invocation.
package config

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
	"github.com/jdecool/dependency-diff-notes/internal/report"
)

// Forge identifies which code-hosting platform (see CONTEXT.md) the bot is
// running against for this invocation.
type Forge int

const (
	// GitLab is the default Forge, detected in the absence of GitHub
	// Actions' own environment variables.
	GitLab Forge = iota
	GitHub
)

// String returns the human-readable Forge name, used in flag descriptions
// and error messages.
func (f Forge) String() string {
	if f == GitHub {
		return "GitHub"
	}
	return "GitLab"
}

// ReportDestination selects where the Dependency Report lands on a Change
// Request (see CONTEXT.md: Report Destination). Exactly one destination is in
// effect per run — the bot maintains the report there and removes it from the
// other one.
type ReportDestination int

const (
	// DestinationComment is the default: the Bot Comment, a comment of the
	// bot's own on the Change Request.
	DestinationComment ReportDestination = iota
	// DestinationDescription is the Description Region, a delimited region
	// of the Change Request's own description.
	DestinationDescription
)

// String returns the destination's CLI spelling, so error messages and flag
// descriptions use the same word an operator types.
func (d ReportDestination) String() string {
	if d == DestinationDescription {
		return "description"
	}
	return "comment"
}

// parseReportDestination parses the --report-destination value. Empty means
// the default (the Bot Comment); anything unrecognized is a hard error, so an
// operator learns immediately that their pipeline is not publishing where they
// think it is, rather than silently getting the default.
func parseReportDestination(raw string) (ReportDestination, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "comment":
		return DestinationComment, nil
	case "description":
		return DestinationDescription, nil
	default:
		return 0, fmt.Errorf("report-destination: unknown destination %q (want \"comment\" or \"description\")", raw)
	}
}

// parseReportFold parses the --report-fold value into the Report Fold the
// report package renders with (see CONTEXT.md: Report Fold). Empty means the
// default, folding at Development dependencies; anything unrecognized is a
// hard error, for the same reason an unknown destination is — an operator
// finds out immediately rather than silently getting the default.
func parseReportFold(raw string) (report.Fold, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "development":
		return report.FoldDevelopment, nil
	case "ecosystem":
		return report.FoldEcosystem, nil
	case "none":
		return report.FoldNone, nil
	default:
		return 0, fmt.Errorf("report-fold: unknown fold %q (want \"development\", \"ecosystem\" or \"none\")", raw)
	}
}

// PipRequirementsFormat selects which pip Requirements Format (see
// CONTEXT.md) the bot reads dependency state from.
type PipRequirementsFormat int

const (
	// PipRequirementsFormatAuto is the default: both requirements.txt and
	// pyproject.toml are checked for at each ref, independently, and it is
	// an error for both to be present at once (see CONTEXT.md: Requirements
	// Format).
	PipRequirementsFormatAuto PipRequirementsFormat = iota
	// PipRequirementsFormatRequirements forces requirements.txt; pyproject.toml
	// is never read, so it cannot conflict.
	PipRequirementsFormatRequirements
	// PipRequirementsFormatPyproject forces pyproject.toml; requirements.txt
	// is never read, so it cannot conflict.
	PipRequirementsFormatPyproject
)

// String returns the format's CLI spelling, so error messages and flag
// descriptions use the same word an operator types.
func (f PipRequirementsFormat) String() string {
	switch f {
	case PipRequirementsFormatRequirements:
		return "requirements"
	case PipRequirementsFormatPyproject:
		return "pyproject"
	default:
		return "auto"
	}
}

// parsePipRequirementsFormat parses the --pip-requirements-format value.
// Empty means the default (auto-detect, per-ref, erroring if both formats
// are present); anything unrecognized is a hard error, for the same reason
// an unknown report destination is — an operator finds out immediately
// rather than the flag being silently ignored.
func parsePipRequirementsFormat(raw string) (PipRequirementsFormat, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return PipRequirementsFormatAuto, nil
	case "requirements":
		return PipRequirementsFormatRequirements, nil
	case "pyproject":
		return PipRequirementsFormatPyproject, nil
	default:
		return 0, fmt.Errorf("pip-requirements-format: unknown format %q (want \"requirements\" or \"pyproject\")", raw)
	}
}

// Config holds everything the bot needs to run for one invocation.
type Config struct {
	Forge Forge

	GitLabServerURL  string // GitLab only; empty on GitHub (api.github.com is hardcoded)
	ProjectID        string // GitLab project ID, or GitHub "owner/repo"
	ChangeRequestIID string // Merge Request IID (GitLab) or Pull Request number (GitHub)
	TargetBranch     string
	Source           string // Local Comparison only (see CONTEXT.md): the new side to compare against TargetBranch — empty means the on-disk working tree, otherwise a git ref (e.g. "HEAD"). Ignored in a Change Request context.
	Token            string
	ComposerLockPath string // path to composer.lock (Composer Ecosystem, see CONTEXT.md)
	NPMLockPath      string // path to package-lock.json (npm Ecosystem, see CONTEXT.md)
	PnpmLockPath     string // path to pnpm-lock.yaml (pnpm Ecosystem, see CONTEXT.md)
	UvLockPath       string // path to uv.lock (uv Ecosystem, see CONTEXT.md)
	YarnLockPath     string // path to yarn.lock (Yarn Ecosystem, see CONTEXT.md)

	// PipRequirementsPath is the path to the pip Ecosystem's Requirements
	// File (see CONTEXT.md), defaulting to requirements.txt.
	PipRequirementsPath string

	// PipDevRequirementsPath is the path to a second Requirements File
	// holding the pip Ecosystem's development dependencies. It has no
	// default: a requirements.txt file records no production/development
	// distinction of its own, so unless the operator names the second file
	// there is nothing to say the first one holds production dependencies,
	// and the pip section reports a single undifferentiated Dependencies
	// group instead (see CONTEXT.md: Requirements File). It only applies
	// when the Requirements Format in effect is requirements.txt — set
	// alongside a pyproject.toml read, it is a configuration error, since
	// pyproject.toml supplies the split itself via [dependency-groups] (see
	// docs/adr/0011-pyproject-toml-requirements-format.md).
	PipDevRequirementsPath string

	// PipRequirementsFormat selects which pip Requirements Format to read
	// (see CONTEXT.md). Defaults to auto-detection.
	PipRequirementsFormat PipRequirementsFormat

	// PipPyprojectPath is the path to pyproject.toml (the pyproject
	// Requirements Format, see CONTEXT.md), defaulting to "pyproject.toml".
	PipPyprojectPath string

	RepoDir                string
	InChangeRequestContext bool // true iff ChangeRequestIID resolved to a non-empty value

	// ReportDestination is where the Dependency Report is published in a
	// Change Request context (see CONTEXT.md: Report Destination). It has no
	// effect on a Local Comparison, which prints to the terminal and
	// publishes nothing.
	ReportDestination ReportDestination

	// ReportFold is the outermost level of the Dependency Report that starts
	// collapsed (see CONTEXT.md: Report Fold). It is presentation only, and
	// like ReportDestination it has no effect on a Local Comparison, whose
	// terminal output always prints in full.
	ReportFold report.Fold

	// ConsideredEcosystems is the operator-declared allowlist of Ecosystems the
	// bot is permitted to examine for this run (see CONTEXT.md: Considered
	// Ecosystems). The empty set means "consider all" — the default, and the
	// historical behavior. Consult it through ConsidersEcosystem, never
	// directly, so the empty-means-all rule stays in one place.
	ConsideredEcosystems lockfile.EcosystemSet
}

// ConsidersEcosystem reports whether e is within the Considered Ecosystems for
// this run: true when the allowlist is empty (consider all) or explicitly
// contains e.
func (c Config) ConsidersEcosystem(e lockfile.Ecosystem) bool {
	return c.ConsideredEcosystems.IsEmpty() || c.ConsideredEcosystems.Contains(e)
}

const (
	defaultComposerLockPath    = "composer.lock"
	defaultNPMLockPath         = "package-lock.json"
	defaultPipRequirementsPath = "requirements.txt"
	defaultPipPyprojectPath    = "pyproject.toml"
	defaultPnpmLockPath        = "pnpm-lock.yaml"
	defaultUvLockPath          = "uv.lock"
	defaultYarnLockPath        = "yarn.lock"
	defaultRepoDir             = "."
)

// githubRefPullPattern matches the ref format GitHub Actions sets for
// pull_request (and pull_request_target) events: "refs/pull/<number>/merge".
// Any other ref (e.g. "refs/heads/main" on a push event) means the run isn't
// tied to a pull request.
var githubRefPullPattern = regexp.MustCompile(`^refs/pull/(\d+)/merge$`)

// parseGitHubPRNumber extracts the pull request number from a GITHUB_REF
// value, or returns "" if ref isn't a pull_request-event ref.
func parseGitHubPRNumber(ref string) string {
	m := githubRefPullPattern.FindStringSubmatch(ref)
	if m == nil {
		return ""
	}
	return m[1]
}

// Detect reports which Forge the bot is running under, based on the
// environment variables each CI system sets on its own runners: GitHub
// Actions always sets GITHUB_ACTIONS=true. Anything else defaults to GitLab.
func Detect() Forge {
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		return GitHub
	}
	return GitLab
}

// Load resolves configuration from CLI args (e.g. os.Args[1:]) and environment
// variables (read via os.Getenv), with flags taking precedence over the
// corresponding environment variable when both are set. Which environment
// variables are consulted depends on the Forge detected by Detect.
func Load(args []string) (Config, error) {
	fs := flag.NewFlagSet("dependency-diff-notes", flag.ContinueOnError)

	serverURL := fs.String("server-url", "", "GitLab server URL (default: $CI_SERVER_URL; unused on GitHub)")
	projectID := fs.String("project-id", "", "GitLab project ID or GitHub repository (default: $CI_PROJECT_ID or $GITHUB_REPOSITORY)")
	requestIID := fs.String("request-iid", "", "Change Request IID/number (default: $CI_MERGE_REQUEST_IID, or parsed from $GITHUB_REF)")
	targetBranch := fs.String("target-branch", "", "Change Request target branch (default: $CI_MERGE_REQUEST_TARGET_BRANCH_NAME or $GITHUB_BASE_REF); outside a Change Request, the base branch of a local comparison")
	source := fs.String("source", "", "Local comparison only: the new side to compare against --target-branch — a git ref like \"HEAD\", or empty for the on-disk working tree")
	token := fs.String("token", "", "Forge API token (default: $DEPENDENCY_DIFF_NOTES_TOKEN or $GITHUB_TOKEN)")
	composerLockPath := fs.String("composer-lock-path", "", "Path to composer.lock (default: $DEPENDENCY_DIFF_NOTES_COMPOSER_LOCK_PATH, or \"composer.lock\")")
	npmLockPath := fs.String("npm-lock-path", "", "Path to package-lock.json (default: $DEPENDENCY_DIFF_NOTES_NPM_LOCK_PATH, or \"package-lock.json\")")
	pipRequirementsPath := fs.String("pip-requirements-path", "", "Path to requirements.txt (default: $DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_PATH, or \"requirements.txt\")")
	pipDevRequirementsPath := fs.String("pip-dev-requirements-path", "", "Path to a second requirements file holding development dependencies; only valid when pip reads requirements.txt (default: $DEPENDENCY_DIFF_NOTES_PIP_DEV_REQUIREMENTS_PATH, or none, in which case pip reports one undifferentiated group)")
	pipRequirementsFormat := fs.String("pip-requirements-format", "", "Which pip Requirements Format to read: \"requirements\" or \"pyproject\" (default: $DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_FORMAT, or auto-detected — an error if both requirements.txt and pyproject.toml are present at the same ref)")
	pipPyprojectPath := fs.String("pip-pyproject-path", "", "Path to pyproject.toml (default: $DEPENDENCY_DIFF_NOTES_PIP_PYPROJECT_PATH, or \"pyproject.toml\")")
	pnpmLockPath := fs.String("pnpm-lock-path", "", "Path to pnpm-lock.yaml (default: $DEPENDENCY_DIFF_NOTES_PNPM_LOCK_PATH, or \"pnpm-lock.yaml\")")
	uvLockPath := fs.String("uv-lock-path", "", "Path to uv.lock (default: $DEPENDENCY_DIFF_NOTES_UV_LOCK_PATH, or \"uv.lock\")")
	yarnLockPath := fs.String("yarn-lock-path", "", "Path to yarn.lock (default: $DEPENDENCY_DIFF_NOTES_YARN_LOCK_PATH, or \"yarn.lock\")")
	repoDir := fs.String("repo-dir", "", "Path to the repository checkout (default: \".\")")
	ecosystems := fs.String("ecosystems", "", "Comma-separated Ecosystems to consider, e.g. \"composer,pnpm\" (default: $DEPENDENCY_DIFF_NOTES_ECOSYSTEMS, or all present)")
	reportDestination := fs.String("report-destination", "", "Where to publish the report: \"comment\" or \"description\" (default: $DEPENDENCY_DIFF_NOTES_REPORT_DESTINATION, or \"comment\"); ignored outside a Change Request")
	reportFold := fs.String("report-fold", "", "Outermost report level that starts collapsed: \"development\", \"ecosystem\" or \"none\" (default: $DEPENDENCY_DIFF_NOTES_REPORT_FOLD, or \"development\"); ignored outside a Change Request")

	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}

	forge := Detect()

	considered, err := parseConsideredEcosystems(resolve(*ecosystems, "DEPENDENCY_DIFF_NOTES_ECOSYSTEMS", ""))
	if err != nil {
		return Config{}, err
	}

	destination, err := parseReportDestination(resolve(*reportDestination, "DEPENDENCY_DIFF_NOTES_REPORT_DESTINATION", ""))
	if err != nil {
		return Config{}, err
	}

	fold, err := parseReportFold(resolve(*reportFold, "DEPENDENCY_DIFF_NOTES_REPORT_FOLD", ""))
	if err != nil {
		return Config{}, err
	}

	pipFormat, err := parsePipRequirementsFormat(resolve(*pipRequirementsFormat, "DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_FORMAT", ""))
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		Forge:             forge,
		ReportDestination: destination,
		ReportFold:        fold,
		ComposerLockPath:  resolve(*composerLockPath, "DEPENDENCY_DIFF_NOTES_COMPOSER_LOCK_PATH", defaultComposerLockPath),
		NPMLockPath:       resolve(*npmLockPath, "DEPENDENCY_DIFF_NOTES_NPM_LOCK_PATH", defaultNPMLockPath),
		PnpmLockPath:      resolve(*pnpmLockPath, "DEPENDENCY_DIFF_NOTES_PNPM_LOCK_PATH", defaultPnpmLockPath),
		UvLockPath:        resolve(*uvLockPath, "DEPENDENCY_DIFF_NOTES_UV_LOCK_PATH", defaultUvLockPath),
		YarnLockPath:      resolve(*yarnLockPath, "DEPENDENCY_DIFF_NOTES_YARN_LOCK_PATH", defaultYarnLockPath),

		PipRequirementsPath:    resolve(*pipRequirementsPath, "DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_PATH", defaultPipRequirementsPath),
		PipDevRequirementsPath: resolve(*pipDevRequirementsPath, "DEPENDENCY_DIFF_NOTES_PIP_DEV_REQUIREMENTS_PATH", ""),
		PipRequirementsFormat:  pipFormat,
		PipPyprojectPath:       resolve(*pipPyprojectPath, "DEPENDENCY_DIFF_NOTES_PIP_PYPROJECT_PATH", defaultPipPyprojectPath),

		RepoDir:              resolveNoEnv(*repoDir, defaultRepoDir),
		Source:               resolveNoEnv(*source, ""),
		ConsideredEcosystems: considered,
	}

	switch forge {
	case GitHub:
		cfg.ProjectID = resolve(*projectID, "GITHUB_REPOSITORY", "")
		cfg.ChangeRequestIID = resolve(*requestIID, "", parseGitHubPRNumber(os.Getenv("GITHUB_REF")))
		cfg.TargetBranch = resolve(*targetBranch, "GITHUB_BASE_REF", "")
		cfg.Token = resolve(*token, "GITHUB_TOKEN", "")
	default:
		cfg.GitLabServerURL = resolve(*serverURL, "CI_SERVER_URL", "")
		cfg.ProjectID = resolve(*projectID, "CI_PROJECT_ID", "")
		cfg.ChangeRequestIID = resolve(*requestIID, "CI_MERGE_REQUEST_IID", "")
		cfg.TargetBranch = resolve(*targetBranch, "CI_MERGE_REQUEST_TARGET_BRANCH_NAME", "")
		cfg.Token = resolve(*token, "DEPENDENCY_DIFF_NOTES_TOKEN", "")
	}

	cfg.InChangeRequestContext = cfg.ChangeRequestIID != ""

	if cfg.InChangeRequestContext {
		if missing := missingSettings(cfg); len(missing) > 0 {
			return Config{}, fmt.Errorf("resolve config: missing required change request settings: %s", strings.Join(missing, ", "))
		}
	}

	return cfg, nil
}

// missingSettings returns the flags/env vars still unresolved that are
// required once the bot has detected it's running in a Change Request
// context, describing each in terms of the active Forge's own env vars.
func missingSettings(cfg Config) []string {
	var missing []string

	if cfg.Forge == GitLab && cfg.GitLabServerURL == "" {
		missing = append(missing, "server-url (or CI_SERVER_URL)")
	}
	if cfg.ProjectID == "" {
		if cfg.Forge == GitHub {
			missing = append(missing, "project-id (or GITHUB_REPOSITORY)")
		} else {
			missing = append(missing, "project-id (or CI_PROJECT_ID)")
		}
	}
	if cfg.TargetBranch == "" {
		if cfg.Forge == GitHub {
			missing = append(missing, "target-branch (or GITHUB_BASE_REF)")
		} else {
			missing = append(missing, "target-branch (or CI_MERGE_REQUEST_TARGET_BRANCH_NAME)")
		}
	}
	if cfg.Token == "" {
		if cfg.Forge == GitHub {
			missing = append(missing, "token (or GITHUB_TOKEN)")
		} else {
			missing = append(missing, "token (or DEPENDENCY_DIFF_NOTES_TOKEN)")
		}
	}

	return missing
}

// parseConsideredEcosystems parses a comma-separated list of Ecosystem tokens
// (e.g. "composer, pnpm") into the Considered Ecosystems set (see CONTEXT.md).
// Tokens are case-insensitive and surrounding whitespace is trimmed; empty
// entries are skipped. An empty or whitespace-only input yields the empty set,
// meaning "consider all". An unrecognized token is a hard error (fail-fast),
// which is what lets a Considered-but-absent Lockfile stay silent elsewhere.
func parseConsideredEcosystems(raw string) (lockfile.EcosystemSet, error) {
	var set lockfile.EcosystemSet

	for _, tok := range strings.Split(raw, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}

		e, err := lockfile.ParseEcosystem(tok)
		if err != nil {
			return 0, fmt.Errorf("ecosystems: %w", err)
		}

		set = set.With(e)
	}

	return set, nil
}

// resolve returns the flag value if set, otherwise the environment variable
// named envVar if set, otherwise def. envVar may be "" to skip the
// environment lookup entirely (the caller has already computed its own
// fallback, e.g. by parsing another variable).
func resolve(flagValue, envVar, def string) string {
	if flagValue != "" {
		return flagValue
	}
	if envVar != "" {
		if v := os.Getenv(envVar); v != "" {
			return v
		}
	}
	return def
}

// resolveNoEnv returns the flag value if set, otherwise def. Used for fields
// without an environment variable fallback.
func resolveNoEnv(flagValue, def string) string {
	if flagValue != "" {
		return flagValue
	}
	return def
}
