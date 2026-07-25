package pep440

import "testing"

func TestCompare(t *testing.T) {
	tests := []struct {
		name   string
		a, b   string
		want   int
		wantOK bool
	}{
		{name: "plain release upgrade", a: "2.30.0", b: "2.31.0", want: -1, wantOK: true},
		{name: "plain release downgrade", a: "2.31.0", b: "2.30.0", want: 1, wantOK: true},
		{name: "equal", a: "2.31.0", b: "2.31.0", want: 0, wantOK: true},

		// PEP 440 shapes SemVer cannot order, which are exactly why this
		// package exists alongside semver (see the package doc).
		{name: "missing trailing segment is zero", a: "1.0", b: "1.0.0", want: 0, wantOK: true},
		{name: "four release segments", a: "1.0.0.1", b: "1.0.0.2", want: -1, wantOK: true},
		{name: "pre-release precedes its release", a: "1.0.0rc1", b: "1.0.0", want: -1, wantOK: true},
		{name: "release precedes its post-release", a: "1.0", b: "1.0.post1", want: -1, wantOK: true},
		{name: "dev-release precedes its release", a: "1.0.dev0", b: "1.0", want: -1, wantOK: true},
		{name: "epoch dominates the release", a: "1!1.0", b: "2.0", want: 1, wantOK: true},
		{name: "calendar versioning", a: "2023.7.22", b: "2023.11.17", want: -1, wantOK: true},
		{name: "single segment release", a: "306", b: "307", want: -1, wantOK: true},

		// Labels a Requirements File yields that are not versions at all. The
		// int must be ignored; the caller reports an undifferentiated change.
		{name: "version range", a: "2.31.0", b: ">=4.0,<5", want: 0, wantOK: false},
		{name: "compatible release operator", a: "~=2.30.0", b: "~=2.31.0", want: 0, wantOK: false},
		{name: "wildcard pin", a: "2.30.*", b: "2.31.*", want: 0, wantOK: false},
		{name: "arbitrary equality", a: "===1.0-custom", b: "===1.1-custom", want: 0, wantOK: false},
		{name: "git url", a: "git+https://example.com/o/r.git", b: "git+https://example.com/o/s.git", want: 0, wantOK: false},
		{name: "unconstrained requirement has no version", a: "", b: "", want: 0, wantOK: false},
		{name: "only one side unorderable", a: "2.31.0", b: "", want: 0, wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotOK := Compare(tt.a, tt.b)
			if gotOK != tt.wantOK {
				t.Fatalf("Compare(%q, %q) ok = %v, want %v", tt.a, tt.b, gotOK, tt.wantOK)
			}
			if got != tt.want {
				t.Errorf("Compare(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}
