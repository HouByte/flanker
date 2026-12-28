package updater

import (
	"fmt"
	"strconv"
	"strings"
)

// version is a parsed release version of the form major.minor.patch with an
// optional prerelease and build suffix.
type version struct {
	major      int
	minor      int
	patch      int
	prerelease string
}

// parseVersion parses a release version. Build metadata is ignored because it
// never takes part in precedence rules.
func parseVersion(value string) (version, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return version{}, fmt.Errorf("version is empty")
	}
	if index := strings.IndexByte(text, '+'); index >= 0 {
		text = text[:index]
	}
	prerelease := ""
	if index := strings.IndexByte(text, '-'); index >= 0 {
		prerelease = text[index+1:]
		text = text[:index]
	}
	parts := strings.Split(text, ".")
	if len(parts) != 3 {
		return version{}, fmt.Errorf("version %q is not major.minor.patch", value)
	}
	numbers := make([]int, 3)
	for index, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil {
			return version{}, fmt.Errorf("version %q has a non numeric component", value)
		}
		if number < 0 {
			return version{}, fmt.Errorf("version %q has a negative component", value)
		}
		numbers[index] = number
	}
	return version{major: numbers[0], minor: numbers[1], patch: numbers[2], prerelease: prerelease}, nil
}

// compare orders two versions by semantic versioning precedence.
func (a version) compare(b version) int {
	for _, pair := range [][2]int{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if pair[0] != pair[1] {
			if pair[0] < pair[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.prerelease == b.prerelease:
		return 0
	case a.prerelease == "":
		return 1
	case b.prerelease == "":
		return -1
	}
	return comparePrerelease(a.prerelease, b.prerelease)
}

// comparePrerelease orders prerelease identifiers by the semantic versioning rules.
func comparePrerelease(a, b string) int {
	left := strings.Split(a, ".")
	right := strings.Split(b, ".")
	for index := 0; index < len(left) && index < len(right); index++ {
		if left[index] == right[index] {
			continue
		}
		leftNumber, leftErr := strconv.Atoi(left[index])
		rightNumber, rightErr := strconv.Atoi(right[index])
		switch {
		case leftErr == nil && rightErr == nil:
			if leftNumber < rightNumber {
				return -1
			}
			return 1
		case leftErr == nil:
			return -1
		case rightErr == nil:
			return 1
		case left[index] < right[index]:
			return -1
		default:
			return 1
		}
	}
	switch {
	case len(left) < len(right):
		return -1
	case len(left) > len(right):
		return 1
	default:
		return 0
	}
}

// isNewer reports whether candidate is a strictly newer release than current.
func isNewer(candidate, current string) (bool, error) {
	parsedCandidate, err := parseVersion(candidate)
	if err != nil {
		return false, err
	}
	parsedCurrent, err := parseVersion(current)
	if err != nil {
		return false, err
	}
	return parsedCandidate.compare(parsedCurrent) > 0, nil
}
