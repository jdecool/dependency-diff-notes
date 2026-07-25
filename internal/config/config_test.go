package config

import (
	"strings"
	"testing"

	"github.com/jdecool/dependency-diff-notes/internal/report"

	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
)

// allEnvVars lists every environment variable Load ever reads, across both
// Forges, so each test case starts from a clean slate regardless of what's
// set in the actual test-runner environment.
var allEnvVars = []string{
	"GITHUB_ACTIONS",
	"CI_SERVER_URL",
	"CI_PROJECT_ID",
	"CI_MERGE_REQUEST_IID",
	"CI_MERGE_REQUEST_TARGET_BRANCH_NAME",
	"DEPENDENCY_DIFF_NOTES_TOKEN",
	"DEPENDENCY_DIFF_NOTES_COMPOSER_LOCK_PATH",
	"DEPENDENCY_DIFF_NOTES_NPM_LOCK_PATH",
	"DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_PATH",
	"DEPENDENCY_DIFF_NOTES_PIP_DEV_REQUIREMENTS_PATH",
	"DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_FORMAT",
	"DEPENDENCY_DIFF_NOTES_PIP_PYPROJECT_PATH",
	"DEPENDENCY_DIFF_NOTES_PNPM_LOCK_PATH",
	"DEPENDENCY_DIFF_NOTES_UV_LOCK_PATH",
	"DEPENDENCY_DIFF_NOTES_YARN_LOCK_PATH",
	"DEPENDENCY_DIFF_NOTES_ECOSYSTEMS",
	"DEPENDENCY_DIFF_NOTES_REPORT_DESTINATION",
	"DEPENDENCY_DIFF_NOTES_REPORT_FOLD",
	"GITHUB_REPOSITORY",
	"GITHUB_REF",
	"GITHUB_BASE_REF",
	"GITHUB_TOKEN",
}

func TestLoad_GitLab(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    Config
		wantErr string // non-empty substring expected in the error, "" means no error
	}{
		{
			name: "flags fully override env",
			args: []string{
				"--server-url", "https://flag.example.com",
				"--project-id", "flag-project",
				"--request-iid", "42",
				"--target-branch", "flag-branch",
				"--token", "flag-token",
				"--composer-lock-path", "flag-composer.lock",
				"--npm-lock-path", "flag-package-lock.json",
				"--pip-requirements-path", "flag-requirements.txt",
				"--pip-dev-requirements-path", "flag-requirements-dev.txt",
				"--pip-requirements-format", "pyproject",
				"--pip-pyproject-path", "flag-pyproject.toml",
				"--pnpm-lock-path", "flag-pnpm-lock.yaml",
				"--uv-lock-path", "flag-uv.lock",
				"--yarn-lock-path", "flag-yarn.lock",
				"--repo-dir", "/flag/repo",
			},
			env: map[string]string{
				"CI_SERVER_URL":                                   "https://env.example.com",
				"CI_PROJECT_ID":                                   "env-project",
				"CI_MERGE_REQUEST_IID":                            "7",
				"CI_MERGE_REQUEST_TARGET_BRANCH_NAME":             "env-branch",
				"DEPENDENCY_DIFF_NOTES_TOKEN":                     "env-token",
				"DEPENDENCY_DIFF_NOTES_COMPOSER_LOCK_PATH":        "env-composer.lock",
				"DEPENDENCY_DIFF_NOTES_NPM_LOCK_PATH":             "env-package-lock.json",
				"DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_PATH":     "env-requirements.txt",
				"DEPENDENCY_DIFF_NOTES_PIP_DEV_REQUIREMENTS_PATH": "env-requirements-dev.txt",
				"DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_FORMAT":   "requirements",
				"DEPENDENCY_DIFF_NOTES_PIP_PYPROJECT_PATH":        "env-pyproject.toml",
				"DEPENDENCY_DIFF_NOTES_PNPM_LOCK_PATH":            "env-pnpm-lock.yaml",
				"DEPENDENCY_DIFF_NOTES_UV_LOCK_PATH":              "env-uv.lock",
				"DEPENDENCY_DIFF_NOTES_YARN_LOCK_PATH":            "env-yarn.lock",
			},
			want: Config{
				Forge:                  GitLab,
				GitLabServerURL:        "https://flag.example.com",
				ProjectID:              "flag-project",
				ChangeRequestIID:       "42",
				TargetBranch:           "flag-branch",
				Token:                  "flag-token",
				ComposerLockPath:       "flag-composer.lock",
				NPMLockPath:            "flag-package-lock.json",
				PipRequirementsPath:    "flag-requirements.txt",
				PipDevRequirementsPath: "flag-requirements-dev.txt",
				PipRequirementsFormat:  PipRequirementsFormatPyproject,
				PipPyprojectPath:       "flag-pyproject.toml",
				PnpmLockPath:           "flag-pnpm-lock.yaml",
				UvLockPath:             "flag-uv.lock",
				YarnLockPath:           "flag-yarn.lock",
				RepoDir:                "/flag/repo",
				InChangeRequestContext: true,
			},
		},
		{
			name: "env-only resolution when no flags given",
			args: []string{},
			env: map[string]string{
				"CI_SERVER_URL":                               "https://env.example.com",
				"CI_PROJECT_ID":                               "env-project",
				"CI_MERGE_REQUEST_IID":                        "7",
				"CI_MERGE_REQUEST_TARGET_BRANCH_NAME":         "env-branch",
				"DEPENDENCY_DIFF_NOTES_TOKEN":                 "env-token",
				"DEPENDENCY_DIFF_NOTES_COMPOSER_LOCK_PATH":    "env-composer.lock",
				"DEPENDENCY_DIFF_NOTES_NPM_LOCK_PATH":         "env-package-lock.json",
				"DEPENDENCY_DIFF_NOTES_PIP_REQUIREMENTS_PATH": "env-requirements.txt",
				"DEPENDENCY_DIFF_NOTES_PNPM_LOCK_PATH":        "env-pnpm-lock.yaml",
				"DEPENDENCY_DIFF_NOTES_YARN_LOCK_PATH":        "env-yarn.lock",
			},
			want: Config{
				Forge:                  GitLab,
				GitLabServerURL:        "https://env.example.com",
				ProjectID:              "env-project",
				ChangeRequestIID:       "7",
				TargetBranch:           "env-branch",
				Token:                  "env-token",
				ComposerLockPath:       "env-composer.lock",
				NPMLockPath:            "env-package-lock.json",
				PipRequirementsPath:    "env-requirements.txt",
				PipPyprojectPath:       defaultPipPyprojectPath,
				PnpmLockPath:           "env-pnpm-lock.yaml",
				UvLockPath:             defaultUvLockPath,
				YarnLockPath:           "env-yarn.lock",
				RepoDir:                defaultRepoDir,
				InChangeRequestContext: true,
			},
		},
		{
			name: "no request IID anywhere means not in change request context and no error",
			args: []string{},
			env:  map[string]string{},
			want: Config{
				Forge:                  GitLab,
				ComposerLockPath:       defaultComposerLockPath,
				NPMLockPath:            defaultNPMLockPath,
				PipRequirementsPath:    defaultPipRequirementsPath,
				PipPyprojectPath:       defaultPipPyprojectPath,
				PnpmLockPath:           defaultPnpmLockPath,
				UvLockPath:             defaultUvLockPath,
				YarnLockPath:           defaultYarnLockPath,
				RepoDir:                defaultRepoDir,
				InChangeRequestContext: false,
			},
		},
		{
			name: "request IID present but token missing is an error",
			args: []string{},
			env: map[string]string{
				"CI_SERVER_URL":                       "https://env.example.com",
				"CI_PROJECT_ID":                       "env-project",
				"CI_MERGE_REQUEST_IID":                "7",
				"CI_MERGE_REQUEST_TARGET_BRANCH_NAME": "env-branch",
			},
			wantErr: "token",
		},
		{
			name: "ComposerLockPath and RepoDir default correctly when unset",
			args: []string{},
			env:  map[string]string{},
			want: Config{
				Forge:                  GitLab,
				ComposerLockPath:       defaultComposerLockPath,
				NPMLockPath:            defaultNPMLockPath,
				PipRequirementsPath:    defaultPipRequirementsPath,
				PipPyprojectPath:       defaultPipPyprojectPath,
				PnpmLockPath:           defaultPnpmLockPath,
				UvLockPath:             defaultUvLockPath,
				YarnLockPath:           defaultYarnLockPath,
				RepoDir:                defaultRepoDir,
				InChangeRequestContext: false,
			},
		},
		{
			name: "request IID present but server-url and project-id missing lists both",
			args: []string{
				"--request-iid", "1",
				"--target-branch", "main",
				"--token", "tok",
			},
			env:     map[string]string{},
			wantErr: "server-url",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range allEnvVars {
				t.Setenv(name, tt.env[name])
			}

			got, err := Load(tt.args)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Load() error = nil, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %q, want it to contain %q", err.Error(), tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLoad_GitHub(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "pull_request event resolves from GitHub Actions env",
			args: []string{},
			env: map[string]string{
				"GITHUB_ACTIONS":    "true",
				"GITHUB_REPOSITORY": "acme/widget",
				"GITHUB_REF":        "refs/pull/57/merge",
				"GITHUB_BASE_REF":   "main",
				"GITHUB_TOKEN":      "gh-token",
			},
			want: Config{
				Forge:                  GitHub,
				ProjectID:              "acme/widget",
				ChangeRequestIID:       "57",
				TargetBranch:           "main",
				Token:                  "gh-token",
				ComposerLockPath:       defaultComposerLockPath,
				NPMLockPath:            defaultNPMLockPath,
				PipRequirementsPath:    defaultPipRequirementsPath,
				PipPyprojectPath:       defaultPipPyprojectPath,
				PnpmLockPath:           defaultPnpmLockPath,
				UvLockPath:             defaultUvLockPath,
				YarnLockPath:           defaultYarnLockPath,
				RepoDir:                defaultRepoDir,
				InChangeRequestContext: true,
			},
		},
		{
			name: "flags override GitHub env",
			args: []string{
				"--project-id", "flag/repo",
				"--request-iid", "99",
				"--target-branch", "flag-branch",
				"--token", "flag-token",
			},
			env: map[string]string{
				"GITHUB_ACTIONS":    "true",
				"GITHUB_REPOSITORY": "acme/widget",
				"GITHUB_REF":        "refs/pull/57/merge",
				"GITHUB_BASE_REF":   "main",
				"GITHUB_TOKEN":      "gh-token",
			},
			want: Config{
				Forge:                  GitHub,
				ProjectID:              "flag/repo",
				ChangeRequestIID:       "99",
				TargetBranch:           "flag-branch",
				Token:                  "flag-token",
				ComposerLockPath:       defaultComposerLockPath,
				NPMLockPath:            defaultNPMLockPath,
				PipRequirementsPath:    defaultPipRequirementsPath,
				PipPyprojectPath:       defaultPipPyprojectPath,
				PnpmLockPath:           defaultPnpmLockPath,
				UvLockPath:             defaultUvLockPath,
				YarnLockPath:           defaultYarnLockPath,
				RepoDir:                defaultRepoDir,
				InChangeRequestContext: true,
			},
		},
		{
			name: "push event ref means not in change request context and no error",
			args: []string{},
			env: map[string]string{
				"GITHUB_ACTIONS":    "true",
				"GITHUB_REPOSITORY": "acme/widget",
				"GITHUB_REF":        "refs/heads/main",
			},
			want: Config{
				Forge:                  GitHub,
				ProjectID:              "acme/widget",
				ComposerLockPath:       defaultComposerLockPath,
				NPMLockPath:            defaultNPMLockPath,
				PipRequirementsPath:    defaultPipRequirementsPath,
				PipPyprojectPath:       defaultPipPyprojectPath,
				PnpmLockPath:           defaultPnpmLockPath,
				UvLockPath:             defaultUvLockPath,
				YarnLockPath:           defaultYarnLockPath,
				RepoDir:                defaultRepoDir,
				InChangeRequestContext: false,
			},
		},
		{
			name: "pull request event but token missing is an error",
			args: []string{},
			env: map[string]string{
				"GITHUB_ACTIONS":    "true",
				"GITHUB_REPOSITORY": "acme/widget",
				"GITHUB_REF":        "refs/pull/57/merge",
				"GITHUB_BASE_REF":   "main",
			},
			wantErr: "token (or GITHUB_TOKEN)",
		},
		{
			name: "server-url is never required on GitHub",
			args: []string{},
			env: map[string]string{
				"GITHUB_ACTIONS":    "true",
				"GITHUB_REPOSITORY": "acme/widget",
				"GITHUB_REF":        "refs/pull/57/merge",
				"GITHUB_BASE_REF":   "main",
				"GITHUB_TOKEN":      "gh-token",
			},
			want: Config{
				Forge:                  GitHub,
				ProjectID:              "acme/widget",
				ChangeRequestIID:       "57",
				TargetBranch:           "main",
				Token:                  "gh-token",
				ComposerLockPath:       defaultComposerLockPath,
				NPMLockPath:            defaultNPMLockPath,
				PipRequirementsPath:    defaultPipRequirementsPath,
				PipPyprojectPath:       defaultPipPyprojectPath,
				PnpmLockPath:           defaultPnpmLockPath,
				UvLockPath:             defaultUvLockPath,
				YarnLockPath:           defaultYarnLockPath,
				RepoDir:                defaultRepoDir,
				InChangeRequestContext: true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range allEnvVars {
				t.Setenv(name, tt.env[name])
			}

			got, err := Load(tt.args)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Load() error = nil, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %q, want it to contain %q", err.Error(), tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLoad_ConsideredEcosystems(t *testing.T) {
	// These cases run outside a change request context (no request IID), so
	// Load returns the resolved Config without requiring the Forge settings;
	// only the ConsideredEcosystems resolution is under test. The other fields
	// take their defaults.
	base := Config{
		Forge:                  GitLab,
		ComposerLockPath:       defaultComposerLockPath,
		NPMLockPath:            defaultNPMLockPath,
		PipRequirementsPath:    defaultPipRequirementsPath,
		PipPyprojectPath:       defaultPipPyprojectPath,
		PnpmLockPath:           defaultPnpmLockPath,
		UvLockPath:             defaultUvLockPath,
		YarnLockPath:           defaultYarnLockPath,
		RepoDir:                defaultRepoDir,
		InChangeRequestContext: false,
	}

	withConsidered := func(es ...lockfile.Ecosystem) Config {
		cfg := base
		for _, e := range es {
			cfg.ConsideredEcosystems = cfg.ConsideredEcosystems.With(e)
		}
		return cfg
	}

	tests := []struct {
		name        string
		args        []string
		env         map[string]string
		wantErr     string // non-empty substring expected in the error, "" means no error
		want        Config
		wantConsids map[lockfile.Ecosystem]bool // expected ConsidersEcosystem results
	}{
		{
			name:        "unset means empty set, all considered",
			args:        []string{},
			want:        base,
			wantConsids: map[lockfile.Ecosystem]bool{lockfile.Composer: true, lockfile.NPM: true, lockfile.Pnpm: true},
		},
		{
			name:        "flag restricts to a subset",
			args:        []string{"--ecosystems", "composer,pnpm"},
			want:        withConsidered(lockfile.Composer, lockfile.Pnpm),
			wantConsids: map[lockfile.Ecosystem]bool{lockfile.Composer: true, lockfile.NPM: false, lockfile.Pnpm: true},
		},
		{
			name:        "case-insensitive with surrounding whitespace",
			args:        []string{"--ecosystems", "Composer,  PNPM "},
			want:        withConsidered(lockfile.Composer, lockfile.Pnpm),
			wantConsids: map[lockfile.Ecosystem]bool{lockfile.Composer: true, lockfile.NPM: false, lockfile.Pnpm: true},
		},
		{
			name:        "env var is honored when the flag is absent",
			args:        []string{},
			env:         map[string]string{"DEPENDENCY_DIFF_NOTES_ECOSYSTEMS": "npm"},
			want:        withConsidered(lockfile.NPM),
			wantConsids: map[lockfile.Ecosystem]bool{lockfile.Composer: false, lockfile.NPM: true, lockfile.Pnpm: false},
		},
		{
			name:        "flag overrides env",
			args:        []string{"--ecosystems", "composer"},
			env:         map[string]string{"DEPENDENCY_DIFF_NOTES_ECOSYSTEMS": "npm"},
			want:        withConsidered(lockfile.Composer),
			wantConsids: map[lockfile.Ecosystem]bool{lockfile.Composer: true, lockfile.NPM: false, lockfile.Pnpm: false},
		},
		{
			name:    "unknown token is a fail-fast error",
			args:    []string{"--ecosystems", "composer,pmpm"},
			wantErr: "unknown ecosystem",
		},
		{
			name:        "flag accepts yarn",
			args:        []string{"--ecosystems", "yarn"},
			want:        withConsidered(lockfile.Yarn),
			wantConsids: map[lockfile.Ecosystem]bool{lockfile.Composer: false, lockfile.NPM: false, lockfile.Pnpm: false, lockfile.Yarn: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range allEnvVars {
				t.Setenv(name, tt.env[name])
			}

			got, err := Load(tt.args)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Load() error = nil, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %q, want it to contain %q", err.Error(), tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
			for e, want := range tt.wantConsids {
				if got.ConsidersEcosystem(e) != want {
					t.Errorf("ConsidersEcosystem(%v) = %v, want %v", e, got.ConsidersEcosystem(e), want)
				}
			}
		})
	}
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name          string
		githubActions string
		want          Forge
	}{
		{name: "GITHUB_ACTIONS=true means GitHub", githubActions: "true", want: GitHub},
		{name: "GITHUB_ACTIONS unset means GitLab", githubActions: "", want: GitLab},
		{name: "GITHUB_ACTIONS=false means GitLab", githubActions: "false", want: GitLab},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GITHUB_ACTIONS", tt.githubActions)
			if got := Detect(); got != tt.want {
				t.Errorf("Detect() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseGitHubPRNumber(t *testing.T) {
	tests := []struct {
		name string
		ref  string
		want string
	}{
		{name: "pull request ref", ref: "refs/pull/57/merge", want: "57"},
		{name: "branch ref", ref: "refs/heads/main", want: ""},
		{name: "tag ref", ref: "refs/tags/v1.0.0", want: ""},
		{name: "empty ref", ref: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseGitHubPRNumber(tt.ref); got != tt.want {
				t.Errorf("parseGitHubPRNumber(%q) = %q, want %q", tt.ref, got, tt.want)
			}
		})
	}
}

func TestLoad_ReportDestination(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    ReportDestination
		wantErr string // non-empty substring expected in the error, "" means no error
	}{
		{
			name: "unset defaults to the Bot Comment",
			args: []string{},
			want: DestinationComment,
		},
		{
			name: "flag selects the description",
			args: []string{"--report-destination", "description"},
			want: DestinationDescription,
		},
		{
			name: "flag selects the comment explicitly",
			args: []string{"--report-destination", "comment"},
			want: DestinationComment,
		},
		{
			name: "case-insensitive with surrounding whitespace",
			args: []string{"--report-destination", "  Description "},
			want: DestinationDescription,
		},
		{
			name: "env var is honored when the flag is absent",
			args: []string{},
			env:  map[string]string{"DEPENDENCY_DIFF_NOTES_REPORT_DESTINATION": "description"},
			want: DestinationDescription,
		},
		{
			name: "flag overrides env",
			args: []string{"--report-destination", "comment"},
			env:  map[string]string{"DEPENDENCY_DIFF_NOTES_REPORT_DESTINATION": "description"},
			want: DestinationComment,
		},
		{
			// An irrelevant option is tolerated, an incomprehensible one is
			// not: an operator must learn immediately that their pipeline
			// is not publishing where they think it is.
			name:    "unknown destination is a fail-fast error",
			args:    []string{"--report-destination", "banana"},
			wantErr: "unknown destination",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range allEnvVars {
				t.Setenv(name, tt.env[name])
			}

			got, err := Load(tt.args)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Load() error = nil, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %q, want it to contain %q", err.Error(), tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if got.ReportDestination != tt.want {
				t.Errorf("ReportDestination = %v, want %v", got.ReportDestination, tt.want)
			}
		})
	}
}

func TestLoad_ReportFold(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    report.Fold
		wantErr string // non-empty substring expected in the error, "" means no error
	}{
		{
			name: "unset folds at development dependencies",
			args: []string{},
			want: report.FoldDevelopment,
		},
		{
			name: "flag folds at the ecosystem",
			args: []string{"--report-fold", "ecosystem"},
			want: report.FoldEcosystem,
		},
		{
			name: "flag disables folding",
			args: []string{"--report-fold", "none"},
			want: report.FoldNone,
		},
		{
			name: "flag selects the default explicitly",
			args: []string{"--report-fold", "development"},
			want: report.FoldDevelopment,
		},
		{
			name: "case-insensitive with surrounding whitespace",
			args: []string{"--report-fold", "  Ecosystem "},
			want: report.FoldEcosystem,
		},
		{
			name: "env var is honored when the flag is absent",
			args: []string{},
			env:  map[string]string{"DEPENDENCY_DIFF_NOTES_REPORT_FOLD": "none"},
			want: report.FoldNone,
		},
		{
			name: "flag overrides env",
			args: []string{"--report-fold", "development"},
			env:  map[string]string{"DEPENDENCY_DIFF_NOTES_REPORT_FOLD": "none"},
			want: report.FoldDevelopment,
		},
		{
			// Fails fast for the same reason an unknown destination does: a
			// silent fallback to the default would leave an operator believing
			// their report renders in a shape it does not.
			name:    "unknown fold is a fail-fast error",
			args:    []string{"--report-fold", "collapsed"},
			wantErr: "unknown fold",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range allEnvVars {
				t.Setenv(name, tt.env[name])
			}

			got, err := Load(tt.args)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Load() error = nil, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %q, want it to contain %q", err.Error(), tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if got.ReportFold != tt.want {
				t.Errorf("ReportFold = %v, want %v", got.ReportFold, tt.want)
			}
		})
	}
}
