package update

import (
	"cmp"
	"strconv"
	"strings"
)

// semver is a parsed X.Y.Z[-pre][+build] version. Build metadata is
// dropped, as semver says it does not take part in precedence.
type semver struct {
	major, minor, patch uint64
	pre                 []string
}

// maxVersionLen caps what a tag from GitHub may be before it is parsed.
const maxVersionLen = 64

// parseVersion reads a version or a release tag such as "v0.2.0" or
// "0.3.0-rc.1". Pre-release and build identifiers may hold only
// [0-9A-Za-z-]. Anything else, "dev" or a tag longer than maxVersionLen
// included, is not a version.
func parseVersion(s string) (semver, bool) {
	if len(s) > maxVersionLen {
		return semver{}, false
	}
	s = strings.TrimPrefix(s, "v")
	s, build, hasBuild := strings.Cut(s, "+")
	if hasBuild && !validIdents(build) {
		return semver{}, false
	}
	core, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	var nums [3]uint64
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return semver{}, false
		}
		nums[i] = n
	}
	v := semver{major: nums[0], minor: nums[1], patch: nums[2]}
	if hasPre {
		if !validIdents(pre) {
			return semver{}, false
		}
		v.pre = strings.Split(pre, ".")
	}
	return v, true
}

// validIdents reports whether s is dot-separated, non-empty identifiers of
// [0-9A-Za-z-].
func validIdents(s string) bool {
	for _, id := range strings.Split(s, ".") {
		if id == "" {
			return false
		}
		for _, r := range id {
			if !('0' <= r && r <= '9' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || r == '-') {
				return false
			}
		}
	}
	return true
}

func (v semver) String() string {
	s := strconv.FormatUint(v.major, 10) + "." + strconv.FormatUint(v.minor, 10) + "." + strconv.FormatUint(v.patch, 10)
	if len(v.pre) > 0 {
		s += "-" + strings.Join(v.pre, ".")
	}
	return s
}

// compareVersions orders a and b by semver precedence: -1, 0 or +1. A
// pre-release sorts before its release (0.3.0-rc.1 < 0.3.0), and its
// identifiers compare one by one: numbers numerically and below words,
// words in ASCII order, a shorter list first when the rest is equal.
func compareVersions(a, b semver) int {
	if c := cmp.Compare(a.major, b.major); c != 0 {
		return c
	}
	if c := cmp.Compare(a.minor, b.minor); c != 0 {
		return c
	}
	if c := cmp.Compare(a.patch, b.patch); c != 0 {
		return c
	}
	switch {
	case len(a.pre) == 0 && len(b.pre) == 0:
		return 0
	case len(a.pre) == 0:
		return 1
	case len(b.pre) == 0:
		return -1
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		if c := comparePre(a.pre[i], b.pre[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a.pre), len(b.pre))
}

func comparePre(a, b string) int {
	an, aErr := strconv.ParseUint(a, 10, 64)
	bn, bErr := strconv.ParseUint(b, 10, 64)
	switch {
	case aErr == nil && bErr == nil:
		return cmp.Compare(an, bn)
	case aErr == nil:
		return -1
	case bErr == nil:
		return 1
	}
	return strings.Compare(a, b)
}
