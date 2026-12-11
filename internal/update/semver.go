package update

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var versionPattern = regexp.MustCompile(`^[vV]?([0-9]+)\.([0-9]+)\.([0-9]+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

type semanticVersion struct {
	major      int
	minor      int
	patch      int
	prerelease []string
}

// NormalizeVersion removes an optional v prefix and surrounding whitespace.
func NormalizeVersion(v string) string {
	return strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "V")
}

func parseVersion(v string) (semanticVersion, error) {
	m := versionPattern.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return semanticVersion{}, fmt.Errorf("invalid semantic version %q", v)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch, _ := strconv.Atoi(m[3])
	var pre []string
	if m[4] != "" {
		pre = strings.Split(m[4], ".")
	}
	return semanticVersion{major: major, minor: minor, patch: patch, prerelease: pre}, nil
}

// IsNewer reports whether latest is strictly newer than current.
func IsNewer(current, latest string) bool {
	a, err := parseVersion(current)
	if err != nil {
		return false
	}
	b, err := parseVersion(latest)
	if err != nil {
		return false
	}
	return compareVersions(a, b) < 0
}

// IsOlder reports whether current is strictly older than latest.
func IsOlder(current, latest string) bool {
	return IsNewer(current, latest)
}

func compareVersions(a, b semanticVersion) int {
	if c := compareInt(a.major, b.major); c != 0 {
		return c
	}
	if c := compareInt(a.minor, b.minor); c != 0 {
		return c
	}
	if c := compareInt(a.patch, b.patch); c != 0 {
		return c
	}
	if len(a.prerelease) == 0 && len(b.prerelease) == 0 {
		return 0
	}
	if len(a.prerelease) == 0 {
		return 1
	}
	if len(b.prerelease) == 0 {
		return -1
	}
	for i := 0; i < len(a.prerelease) && i < len(b.prerelease); i++ {
		if c := comparePrerelease(a.prerelease[i], b.prerelease[i]); c != 0 {
			return c
		}
	}
	return compareInt(len(a.prerelease), len(b.prerelease))
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func comparePrerelease(a, b string) int {
	an, aerr := strconv.Atoi(a)
	bn, berr := strconv.Atoi(b)
	switch {
	case aerr == nil && berr == nil:
		return compareInt(an, bn)
	case aerr == nil:
		return -1
	case berr == nil:
		return 1
	default:
		return strings.Compare(a, b)
	}
}
