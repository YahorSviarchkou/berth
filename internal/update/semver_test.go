package update

import (
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"v0.2.0", "0.2.0", true},
		{"0.2.0", "0.2.0", true},
		{"v1.10.3-rc.1", "1.10.3-rc.1", true},
		{"v1.0.0+build.5", "1.0.0", true},
		{"v1.0.0-beta+exp", "1.0.0-beta", true},
		{"dev", "", false},
		{"", "", false},
		{"v1.2", "", false},
		{"v1.2.3.4", "", false},
		{"v1.x.3", "", false},
		{"v1.2.3-", "", false},
		{"v1.2.3-rc..1", "", false},
		{"v1.2.3-rc_1", "", false},
		{"v1.2.3-<b>", "", false},
		{"v1.2.3+build!", "", false},
		{"v1.2.3-rc-1.x-y", "1.2.3-rc-1.x-y", true},
		{" v1.2.3", "", false},
		{"v+1.2.3", "", false},
		{"v1.2.3-" + strings.Repeat("a", 57), "1.2.3-" + strings.Repeat("a", 57), true},
		{"v1.2.3-" + strings.Repeat("a", 58), "", false},
	} {
		v, ok := parseVersion(tc.in)
		if ok != tc.ok {
			t.Errorf("parseVersion(%q) ok = %v, want %v", tc.in, ok, tc.ok)
			continue
		}
		if ok && v.String() != tc.want {
			t.Errorf("parseVersion(%q) = %s, want %s", tc.in, v, tc.want)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	// Each version is lower than the next, as in the semver spec's example.
	ordered := []string{
		"0.1.9",
		"0.2.0-alpha",
		"0.2.0-alpha.1",
		"0.2.0-alpha.beta",
		"0.2.0-beta",
		"0.2.0-beta.2",
		"0.2.0-beta.11",
		"0.2.0-rc.1",
		"0.2.0",
		"0.2.1",
		"0.10.0",
		"1.0.0",
	}
	for i := range ordered {
		for j := range ordered {
			a, _ := parseVersion(ordered[i])
			b, _ := parseVersion(ordered[j])
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := compareVersions(a, b); got != want {
				t.Errorf("compareVersions(%s, %s) = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}

	a, _ := parseVersion("v1.0.0+one")
	b, _ := parseVersion("1.0.0+two")
	if got := compareVersions(a, b); got != 0 {
		t.Errorf("build metadata changed the order: %d", got)
	}
}
