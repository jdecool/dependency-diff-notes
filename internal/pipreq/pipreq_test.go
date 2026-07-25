package pipreq

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jdecool/dependency-diff-notes/internal/lockfile"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []lockfile.Package
	}{
		{
			name:  "exact pin loses its operator so it can be ordered",
			input: "Django==4.2.11",
			want: []lockfile.Package{
				{Name: "django", Version: "4.2.11", SourceURL: "https://pypi.org/project/django/"},
			},
		},
		{
			name:  "a range is kept verbatim",
			input: "typing_extensions>=4.0,<5",
			want: []lockfile.Package{
				{Name: "typing-extensions", Version: ">=4.0,<5", SourceURL: "https://pypi.org/project/typing-extensions/"},
			},
		},
		{
			name:  "a compatible-release operator is kept verbatim",
			input: "celery ~= 5.3.0",
			want: []lockfile.Package{
				{Name: "celery", Version: "~= 5.3.0", SourceURL: "https://pypi.org/project/celery/"},
			},
		},
		{
			name:  "arbitrary equality is not an exact pin",
			input: "mypkg===1.0-custom",
			want: []lockfile.Package{
				{Name: "mypkg", Version: "===1.0-custom", SourceURL: "https://pypi.org/project/mypkg/"},
			},
		},
		{
			name:  "a wildcard pin names no single version",
			input: "mypkg==2.31.*",
			want: []lockfile.Package{
				{Name: "mypkg", Version: "==2.31.*", SourceURL: "https://pypi.org/project/mypkg/"},
			},
		},
		{
			name:  "a pin with a further clause names no single version",
			input: "mypkg==2.31.0,!=2.31.1",
			want: []lockfile.Package{
				{Name: "mypkg", Version: "==2.31.0,!=2.31.1", SourceURL: "https://pypi.org/project/mypkg/"},
			},
		},
		{
			name:  "an unconstrained requirement has no version",
			input: "urllib3",
			want: []lockfile.Package{
				{Name: "urllib3", Version: "", SourceURL: "https://pypi.org/project/urllib3/"},
			},
		},
		{
			name:  "names are PEP 503 normalized",
			input: "Zope.Interface==5.4.0\nA__B==1.0",
			want: []lockfile.Package{
				{Name: "a-b", Version: "1.0", SourceURL: "https://pypi.org/project/a-b/"},
				{Name: "zope-interface", Version: "5.4.0", SourceURL: "https://pypi.org/project/zope-interface/"},
			},
		},
		{
			name:  "extras are part of the name, sorted and normalized",
			input: "requests[Socks, security]==2.31.0",
			want: []lockfile.Package{
				{Name: "requests[security,socks]", Version: "2.31.0", SourceURL: "https://pypi.org/project/requests/"},
			},
		},
		{
			name:  "a package with and without extras are two requirements",
			input: "requests==2.31.0\nrequests[security]==2.31.0",
			want: []lockfile.Package{
				{Name: "requests", Version: "2.31.0", SourceURL: "https://pypi.org/project/requests/"},
				{Name: "requests[security]", Version: "2.31.0", SourceURL: "https://pypi.org/project/requests/"},
			},
		},
		{
			name:  "an environment marker is part of the name",
			input: `pywin32==306 ; sys_platform == "win32"`,
			want: []lockfile.Package{
				{Name: `pywin32 ; sys_platform == "win32"`, Version: "306", SourceURL: "https://pypi.org/project/pywin32/"},
			},
		},
		{
			name: "marker-split requirements stay two distinct packages",
			input: `typing-extensions==4.0.0 ; python_version < "3.8"
typing-extensions==4.9.0 ; python_version >= "3.8"`,
			want: []lockfile.Package{
				{Name: `typing-extensions ; python_version < "3.8"`, Version: "4.0.0", SourceURL: "https://pypi.org/project/typing-extensions/"},
				{Name: `typing-extensions ; python_version >= "3.8"`, Version: "4.9.0", SourceURL: "https://pypi.org/project/typing-extensions/"},
			},
		},
		{
			name:  "a direct reference splits its url from its ref",
			input: "mypkg @ git+https://github.com/acme/mypkg.git@1f2e3d4",
			want: []lockfile.Package{
				{
					Name:      "mypkg",
					Version:   "git+https://github.com/acme/mypkg.git",
					Reference: "1f2e3d4",
					SourceURL: "https://github.com/acme/mypkg",
				},
			},
		},
		{
			name:  "an egg fragment names the package a url installs",
			input: "git+https://github.com/acme/other.git@main#egg=other-pkg",
			want: []lockfile.Package{
				{
					Name:      "other-pkg",
					Version:   "git+https://github.com/acme/other.git",
					Reference: "main",
					SourceURL: "https://github.com/acme/other",
				},
			},
		},
		{
			name:  "an editable vcs requirement is a requirement",
			input: "-e git+ssh://git@github.com/acme/editable.git@v1.2.0#egg=editable_pkg",
			want: []lockfile.Package{
				{
					Name:      "editable-pkg",
					Version:   "git+ssh://git@github.com/acme/editable.git",
					Reference: "v1.2.0",
					SourceURL: "",
				},
			},
		},
		{
			name:  "a vcs url with no ref keeps its whole url",
			input: "mypkg @ git+https://github.com/acme/mypkg.git",
			want: []lockfile.Package{
				{
					Name:      "mypkg",
					Version:   "git+https://github.com/acme/mypkg.git",
					Reference: "",
					SourceURL: "https://github.com/acme/mypkg",
				},
			},
		},
		{
			name:  "extras survive a direct reference",
			input: "mypkg[redis] @ git+https://github.com/acme/mypkg.git@abc123",
			want: []lockfile.Package{
				{
					Name:      "mypkg[redis]",
					Version:   "git+https://github.com/acme/mypkg.git",
					Reference: "abc123",
					SourceURL: "https://github.com/acme/mypkg",
				},
			},
		},
		{
			name:  "a marker survives a direct reference",
			input: `mypkg @ git+https://github.com/acme/mypkg.git@abc123 ; python_version >= "3.9"`,
			want: []lockfile.Package{
				{
					Name:      `mypkg ; python_version >= "3.9"`,
					Version:   "git+https://github.com/acme/mypkg.git",
					Reference: "abc123",
					SourceURL: "https://github.com/acme/mypkg",
				},
			},
		},
		{
			name:  "an archive url naming no package is skipped",
			input: "https://example.com/downloads/nameless-1.0.tar.gz",
			want:  nil,
		},
		{
			name:  "a local project naming no package is skipped",
			input: "-e .\n./libs/local-thing\n.",
			want:  nil,
		},
		{
			name:  "pip options and includes are not requirements",
			input: "--index-url https://pypi.org/simple\n-r base.txt\n-c pins.txt\n--pre",
			want:  nil,
		},
		{
			name:  "comments and blank lines are ignored",
			input: "# a comment\n\nDjango==4.2.11  # inline comment\n",
			want: []lockfile.Package{
				{Name: "django", Version: "4.2.11", SourceURL: "https://pypi.org/project/django/"},
			},
		},
		{
			name:  "an egg fragment is not mistaken for a comment",
			input: "git+https://github.com/acme/other.git@main#egg=other-pkg",
			want: []lockfile.Package{
				{
					Name:      "other-pkg",
					Version:   "git+https://github.com/acme/other.git",
					Reference: "main",
					SourceURL: "https://github.com/acme/other",
				},
			},
		},
		{
			name:  "a line continuation joins onto one requirement, and hashes are dropped",
			input: "certifi==2023.7.22 \\\n    --hash=sha256:539cc1d1 \\\n    --hash=sha256:0f0d56dc",
			want: []lockfile.Package{
				{Name: "certifi", Version: "2023.7.22", SourceURL: "https://pypi.org/project/certifi/"},
			},
		},
		{
			name:  "carriage returns do not leak into versions",
			input: "Django==4.2.11\r\nurllib3==2.0.7\r\n",
			want: []lockfile.Package{
				{Name: "django", Version: "4.2.11", SourceURL: "https://pypi.org/project/django/"},
				{Name: "urllib3", Version: "2.0.7", SourceURL: "https://pypi.org/project/urllib3/"},
			},
		},
		{
			name:  "an empty file yields no packages",
			input: "",
			want:  nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse([]byte(tt.input))
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}

			if !got.Combined {
				t.Error("Parse() Combined = false, want true: one requirements file never distinguishes production from development")
			}

			if len(got.PackagesDev) != 0 {
				t.Errorf("Parse() PackagesDev = %v, want empty", got.PackagesDev)
			}

			if !reflect.DeepEqual(got.Packages, tt.want) {
				t.Errorf("Parse() Packages =\n%+v\nwant\n%+v", got.Packages, tt.want)
			}
		})
	}
}

// TestParseFixture reads the testdata file, which carries every line shape at
// once, to check that they do not interfere with each other.
func TestParseFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "requirements.txt"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	lock, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	want := []string{
		"celery",
		"certifi",
		"django",
		"editable-pkg",
		"mypkg",
		"other-pkg",
		`pywin32 ; sys_platform == "win32"`,
		"requests[security,socks]",
		"typing-extensions",
		`typing-extensions ; python_version < "3.8"`,
		"urllib3",
		"zope-interface",
	}

	var got []string
	for _, pkg := range lock.Packages {
		got = append(got, pkg.Name)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse() names =\n%q\nwant\n%q", got, want)
	}
}

func TestCompose(t *testing.T) {
	production := lockfile.Lock{
		Combined: true,
		Packages: []lockfile.Package{{Name: "django", Version: "4.2.11"}},
	}
	development := lockfile.Lock{
		Combined: true,
		Packages: []lockfile.Package{{Name: "pytest", Version: "8.0.0"}},
	}

	got := Compose(production, development)

	if got.Combined {
		t.Error("Compose() Combined = true, want false: the two files are what supply the distinction")
	}

	if !reflect.DeepEqual(got.Packages, production.Packages) {
		t.Errorf("Compose() Packages = %+v, want %+v", got.Packages, production.Packages)
	}

	if !reflect.DeepEqual(got.PackagesDev, development.Packages) {
		t.Errorf("Compose() PackagesDev = %+v, want %+v", got.PackagesDev, development.Packages)
	}
}
