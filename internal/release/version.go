package release

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const versionParts = 3

var errBadVersion = errors.New("not a version")

type semver struct {
	numbers [versionParts]int
	pre     []string
}

func parse(text string) (semver, error) {
	text = strings.TrimPrefix(text, tagPrefix)

	core, pre, hasPre := strings.Cut(text, "-")
	fields := strings.Split(core, ".")

	if len(fields) != versionParts {
		return semver{}, fmt.Errorf("%w: %q", errBadVersion, text)
	}

	var parsed semver

	for index, field := range fields {
		number, err := strconv.Atoi(field)
		if err != nil || number < 0 {
			return semver{}, fmt.Errorf("%w: %q", errBadVersion, text)
		}

		parsed.numbers[index] = number
	}

	if hasPre {
		parsed.pre = strings.Split(pre, ".")
	}

	return parsed, nil
}

func comparePre(left, right []string) int {
	switch {
	case len(left) == 0 && len(right) == 0:
		return 0
	case len(left) == 0:
		return 1
	case len(right) == 0:
		return -1
	}

	for index := range min(len(left), len(right)) {
		if order := compareIdentifier(left[index], right[index]); order != 0 {
			return order
		}
	}

	return compareInts(len(left), len(right))
}

func compareIdentifier(left, right string) int {
	leftNumber, leftErr := strconv.Atoi(left)
	rightNumber, rightErr := strconv.Atoi(right)

	switch {
	case leftErr == nil && rightErr == nil:
		return compareInts(leftNumber, rightNumber)
	case leftErr == nil:
		return -1
	case rightErr == nil:
		return 1
	}

	return strings.Compare(left, right)
}

func compareInts(left, right int) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	}

	return 0
}

func Newer(candidate, current string) (bool, error) {
	left, err := parse(candidate)
	if err != nil {
		return false, err
	}

	right, err := parse(current)
	if err != nil {
		return false, err
	}

	for index := range versionParts {
		if order := compareInts(left.numbers[index], right.numbers[index]); order != 0 {
			return order > 0, nil
		}
	}

	return comparePre(left.pre, right.pre) > 0, nil
}
