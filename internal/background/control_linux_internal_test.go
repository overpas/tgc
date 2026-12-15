//go:build linux

package background

import (
	"errors"
	"strings"
	"testing"
)

func TestLoginProblemNamesTheCommandThatTurnsTheStartAtLoginOn(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		output string
		want   string
	}{
		{"enabled", "enabled\n", ""},
		{"unknown", "", ""},
		{"disabled", "disabled\n", "systemctl --user enable tgc.service"},
		{"masked", "masked\n", "systemctl --user unmask tgc.service"},
		{"masked for this boot", "masked-runtime\n", "systemctl --user unmask tgc.service"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := loginProblem(testCase.output)

			if testCase.want == "" && err != nil || testCase.want != "" &&
				(err == nil || !strings.Contains(err.Error(), testCase.want)) {
				t.Fatalf("loginProblem(%q) = %v, want %q", testCase.output, err, testCase.want)
			}
		})
	}
}

func TestLoginProblemIsNotASystemctlFailure(t *testing.T) {
	t.Parallel()

	err := loginProblem("disabled\n")

	if err == nil || errors.Is(err, errSystemctl) {
		t.Fatalf("loginProblem() = %v, want an error that is not errSystemctl", err)
	}
}
