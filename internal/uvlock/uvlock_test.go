package uvlock

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name            string
		input           string
		wantPackages    []lockfile.Package
		wantPackagesDev []lockfile.Package
	}{
		{
			name: "production dependencies are reachable from the root project's own dependencies, transitively",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "flask" }]

[[package]]
name = "flask"
version = "3.1.0"
source = { registry = "https://pypi.org/simple" }
dependencies = [{ name = "werkzeug" }]

[[package]]
name = "werkzeug"
version = "3.1.3"
source = { registry = "https://pypi.org/simple" }`,
			wantPackages: []lockfile.Package{
				{Name: "flask", Version: "3.1.0", SourceURL: "https://pypi.org/project/flask/"},
				{Name: "werkzeug", Version: "3.1.3", SourceURL: "https://pypi.org/project/werkzeug/"},
			},
		},
		{
			name: "every dev-dependencies group is a Development root, flattened",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }

[package.dev-dependencies]
dev = [{ name = "ruff" }]
test = [{ name = "pytest" }]

[[package]]
name = "ruff"
version = "0.8.0"
source = { registry = "https://pypi.org/simple" }

[[package]]
name = "pytest"
version = "8.3.4"
source = { registry = "https://pypi.org/simple" }`,
			wantPackagesDev: []lockfile.Package{
				{Name: "pytest", Version: "8.3.4", SourceURL: "https://pypi.org/project/pytest/"},
				{Name: "ruff", Version: "0.8.0", SourceURL: "https://pypi.org/project/ruff/"},
			},
		},
		{
			name: "a package reachable from both roles is reported as Production only",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "shared" }]

[package.dev-dependencies]
dev = [{ name = "shared" }]

[[package]]
name = "shared"
version = "1.0.0"
source = { registry = "https://pypi.org/simple" }`,
			wantPackages: []lockfile.Package{
				{Name: "shared", Version: "1.0.0", SourceURL: "https://pypi.org/project/shared/"},
			},
		},
		{
			name: "an optional-dependencies group is only followed when a requesting edge names its extra",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "requests", extra = ["socks"] }]

[package.optional-dependencies]
docs = [{ name = "sphinx" }]

[[package]]
name = "requests"
version = "2.32.3"
source = { registry = "https://pypi.org/simple" }

[package.optional-dependencies]
socks = [{ name = "pysocks" }]

[[package]]
name = "pysocks"
version = "1.7.1"
source = { registry = "https://pypi.org/simple" }

[[package]]
name = "sphinx"
version = "8.1.3"
source = { registry = "https://pypi.org/simple" }`,
			wantPackages: []lockfile.Package{
				{Name: "pysocks", Version: "1.7.1", SourceURL: "https://pypi.org/project/pysocks/"},
				{Name: "requests", Version: "2.32.3", SourceURL: "https://pypi.org/project/requests/"},
			},
		},
		{
			name: "a workspace member is walked but not reported, same as the root project",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "libb" }]

[[package]]
name = "libb"
version = "0.2.0"
source = { editable = "packages/libb" }
dependencies = [{ name = "idna" }]

[[package]]
name = "idna"
version = "3.10"
source = { registry = "https://pypi.org/simple" }`,
			wantPackages: []lockfile.Package{
				{Name: "idna", Version: "3.10", SourceURL: "https://pypi.org/project/idna/"},
			},
		},
		{
			name: "a non-editable local directory dependency is walked but not reported",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { editable = "." }
dependencies = [{ name = "otherlib" }]

[[package]]
name = "otherlib"
version = "0.1.0"
source = { directory = "otherlib" }
dependencies = [{ name = "idna" }]

[[package]]
name = "idna"
version = "3.10"
source = { registry = "https://pypi.org/simple" }`,
			wantPackages: []lockfile.Package{
				{Name: "idna", Version: "3.10", SourceURL: "https://pypi.org/project/idna/"},
			},
		},
		{
			name: "a workspace with no root project package still reaches every member's dependencies",
			input: `version = 1

[[package]]
name = "idna"
version = "3.10"
source = { registry = "https://pypi.org/simple" }

[[package]]
name = "libc"
version = "0.1.0"
source = { virtual = "packages/libc" }
dependencies = [{ name = "idna" }]`,
			wantPackages: []lockfile.Package{
				{Name: "idna", Version: "3.10", SourceURL: "https://pypi.org/project/idna/"},
			},
		},
		{
			name: "a git source reports Version, Reference and a browsable repository URL",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "acme-fork" }]

[[package]]
name = "acme-fork"
version = "1.2.3"
source = { git = "https://github.com/acme/acme-fork.git?branch=main#abcdef1234567890abcdef1234567890abcdef12" }`,
			wantPackages: []lockfile.Package{
				{
					Name:      "acme-fork",
					Version:   "1.2.3",
					Reference: "abcdef1234567890abcdef1234567890abcdef12",
					SourceURL: "https://github.com/acme/acme-fork",
				},
			},
		},
		{
			name: "a direct URL source reports no Reference and no SourceURL",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "mypkg" }]

[[package]]
name = "mypkg"
version = "1.0.0"
source = { url = "https://example.com/mypkg-1.0.0-py3-none-any.whl" }`,
			wantPackages: []lockfile.Package{
				{Name: "mypkg", Version: "1.0.0"},
			},
		},
		{
			name: "forked versions of the same name fold into one row, PEP 440 sorted",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "click" }]

[[package]]
name = "click"
version = "8.2.1"
source = { registry = "https://pypi.org/simple" }
resolution-markers = ["python_full_version >= '3.10'"]

[[package]]
name = "click"
version = "8.1.8"
source = { registry = "https://pypi.org/simple" }
resolution-markers = ["python_full_version < '3.10'"]`,
			wantPackages: []lockfile.Package{
				{Name: "click", Version: "8.1.8, 8.2.1", SourceURL: "https://pypi.org/project/click/"},
			},
		},
		{
			name: "forked references of a git-sourced package fold the same way",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "acme-fork" }]

[[package]]
name = "acme-fork"
version = "1.2.3"
source = { git = "https://github.com/acme/acme-fork.git?branch=old#1111111111111111111111111111111111111111" }
resolution-markers = ["python_full_version < '3.10'"]

[[package]]
name = "acme-fork"
version = "1.2.3"
source = { git = "https://github.com/acme/acme-fork.git?branch=main#2222222222222222222222222222222222222222" }
resolution-markers = ["python_full_version >= '3.10'"]`,
			wantPackages: []lockfile.Package{
				{
					Name:      "acme-fork",
					Version:   "1.2.3",
					Reference: "1111111111111111111111111111111111111111, 2222222222222222222222222222222222222222",
					SourceURL: "https://github.com/acme/acme-fork",
				},
			},
		},
		{
			name: "a dependency cycle does not loop forever",
			input: `version = 1

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "a" }]

[[package]]
name = "a"
version = "1.0.0"
source = { registry = "https://pypi.org/simple" }
dependencies = [{ name = "b" }]

[[package]]
name = "b"
version = "1.0.0"
source = { registry = "https://pypi.org/simple" }
dependencies = [{ name = "a" }]`,
			wantPackages: []lockfile.Package{
				{Name: "a", Version: "1.0.0", SourceURL: "https://pypi.org/project/a/"},
				{Name: "b", Version: "1.0.0", SourceURL: "https://pypi.org/project/b/"},
			},
		},
		{
			name:  "no packages at all yields an empty Lock",
			input: `version = 1`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse([]byte(tt.input))
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}

			if got.Combined {
				t.Error("Parse() Combined = true, want false: uv.lock supplies its own Production/Development split")
			}

			if !reflect.DeepEqual(got.Packages, tt.wantPackages) {
				t.Errorf("Parse() Packages =\n%+v\nwant\n%+v", got.Packages, tt.wantPackages)
			}
			if !reflect.DeepEqual(got.PackagesDev, tt.wantPackagesDev) {
				t.Errorf("Parse() PackagesDev =\n%+v\nwant\n%+v", got.PackagesDev, tt.wantPackagesDev)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{
			name:    "malformed TOML is a hard error",
			input:   "[[package\nname = \"broken\"",
			wantErr: "decode uv.lock",
		},
		{
			name: "an unsupported version is a hard error naming what was found and what is supported",
			input: `version = 2

[[package]]
name = "myapp"
version = "0.1.0"
source = { virtual = "." }`,
			wantErr: "unsupported version 2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.input))
			if err == nil {
				t.Fatal("Parse() error = nil, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Parse() error = %q, want it to contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

// TestParseFixture reads the testdata file, which carries a registry
// dependency, a transitive dependency, a workspace member, a requested extra
// and a development dependency all at once, to check that they do not
// interfere with each other. revision is set to a value other than 1 in the
// fixture, checking that it is ignored rather than gated on.
func TestParseFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "realistic.toml"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	lock, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	wantProduction := []string{"certifi", "flask", "pysocks", "requests", "werkzeug"}
	wantDevelopment := []string{"iniconfig", "pytest"}

	if got := names(lock.Packages); !reflect.DeepEqual(got, wantProduction) {
		t.Errorf("Parse() Packages names = %q, want %q", got, wantProduction)
	}
	if got := names(lock.PackagesDev); !reflect.DeepEqual(got, wantDevelopment) {
		t.Errorf("Parse() PackagesDev names = %q, want %q", got, wantDevelopment)
	}
}

func names(packages []lockfile.Package) []string {
	var out []string
	for _, pkg := range packages {
		out = append(out, pkg.Name)
	}
	return out
}
