package pipreq

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
)

func TestParsePyproject(t *testing.T) {
	tests := []struct {
		name            string
		input           string
		wantPackages    []lockfile.Package
		wantPackagesDev []lockfile.Package
	}{
		{
			name:  "project dependencies feed Production, reusing the requirements.txt grammar",
			input: `[project]` + "\n" + `dependencies = ["Django==4.2.11", "typing_extensions>=4.0,<5"]`,
			wantPackages: []lockfile.Package{
				{Name: "django", Version: "4.2.11", SourceURL: "https://pypi.org/project/django/"},
				{Name: "typing-extensions", Version: ">=4.0,<5", SourceURL: "https://pypi.org/project/typing-extensions/"},
			},
		},
		{
			name:  "dynamic dependencies yields no packages, as if the file were absent",
			input: `[project]` + "\n" + `dynamic = ["dependencies"]`,
		},
		{
			name: "optional-dependencies are not read",
			input: `[project]
dependencies = ["Django==4.2.11"]

[project.optional-dependencies]
docs = ["sphinx"]`,
			wantPackages: []lockfile.Package{
				{Name: "django", Version: "4.2.11", SourceURL: "https://pypi.org/project/django/"},
			},
		},
		{
			name: "every dependency-groups entry feeds Development, flattened",
			input: `[dependency-groups]
test = ["pytest==8.0.0"]
lint = ["ruff"]`,
			wantPackagesDev: []lockfile.Package{
				{Name: "pytest", Version: "8.0.0", SourceURL: "https://pypi.org/project/pytest/"},
				{Name: "ruff", SourceURL: "https://pypi.org/project/ruff/"},
			},
		},
		{
			name: "an include-group reference is resolved transitively",
			input: `[dependency-groups]
test = ["pytest"]
dev = [{include-group = "test"}, "black"]`,
			wantPackagesDev: []lockfile.Package{
				{Name: "black", SourceURL: "https://pypi.org/project/black/"},
				{Name: "pytest", SourceURL: "https://pypi.org/project/pytest/"},
			},
		},
		{
			name: "a diamond of includes does not duplicate the shared package",
			input: `[dependency-groups]
base = ["pytest"]
a = [{include-group = "base"}]
b = [{include-group = "base"}]
dev = [{include-group = "a"}, {include-group = "b"}]`,
			wantPackagesDev: []lockfile.Package{
				{Name: "pytest", SourceURL: "https://pypi.org/project/pytest/"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParsePyproject([]byte(tt.input))
			if err != nil {
				t.Fatalf("ParsePyproject() error = %v", err)
			}

			if got.Combined {
				t.Error("ParsePyproject() Combined = true, want false: pyproject.toml supplies its own Production/Development split")
			}

			if !reflect.DeepEqual(got.Packages, tt.wantPackages) {
				t.Errorf("ParsePyproject() Packages =\n%+v\nwant\n%+v", got.Packages, tt.wantPackages)
			}
			if !reflect.DeepEqual(got.PackagesDev, tt.wantPackagesDev) {
				t.Errorf("ParsePyproject() PackagesDev =\n%+v\nwant\n%+v", got.PackagesDev, tt.wantPackagesDev)
			}
		})
	}
}

func TestParsePyprojectErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{
			name:    "malformed TOML is a hard error, unlike requirements.txt",
			input:   "[project\ndependencies = [\"x\"]",
			wantErr: "decode pyproject.toml",
		},
		{
			name: "a dependency-groups cycle is an error rather than an infinite loop",
			input: `[dependency-groups]
a = [{include-group = "b"}]
b = [{include-group = "a"}]`,
			wantErr: "cycle",
		},
		{
			name: "an include-group naming an unknown group is an error",
			input: `[dependency-groups]
dev = [{include-group = "missing"}]`,
			wantErr: "not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParsePyproject([]byte(tt.input))
			if err == nil {
				t.Fatal("ParsePyproject() error = nil, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ParsePyproject() error = %q, want it to contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

// TestParsePyprojectFixture reads the testdata file, which carries project
// dependencies, an ignored optional-dependencies group, and a composed
// dependency-groups table at once, to check that they do not interfere with
// each other.
func TestParsePyprojectFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "pyproject.toml"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	lock, err := ParsePyproject(data)
	if err != nil {
		t.Fatalf("ParsePyproject() error = %v", err)
	}

	wantProduction := []string{"django", "requests[security,socks]", "typing-extensions"}
	wantDevelopment := []string{"coverage", "ipython", "pytest", "ruff"}

	if got := names(lock.Packages); !reflect.DeepEqual(got, wantProduction) {
		t.Errorf("ParsePyproject() Packages names = %q, want %q", got, wantProduction)
	}
	if got := names(lock.PackagesDev); !reflect.DeepEqual(got, wantDevelopment) {
		t.Errorf("ParsePyproject() PackagesDev names = %q, want %q", got, wantDevelopment)
	}
}

func names(packages []lockfile.Package) []string {
	var out []string
	for _, pkg := range packages {
		out = append(out, pkg.Name)
	}
	return out
}
