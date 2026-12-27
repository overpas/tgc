package deskwindow

import (
	"errors"
	"slices"
	"testing"
)

const scriptPath = "/tmp/s"

func TestLinuxWindowUsesTheDefaultTerminalOfTheDesktop(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		present []string
		want    []string
		err     error
	}{
		{
			"both",
			[]string{xdgTerminal, xTerminal},
			[]string{xdgTerminal, shellPath, scriptPath},
			nil,
		},
		{
			"alternative only",
			[]string{xTerminal},
			[]string{xTerminal, "-e", shellPath, scriptPath},
			nil,
		},
		{"none", nil, nil, errNoTerminal},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := terminalProgram(scriptPath, func(path string) bool {
				return slices.Contains(test.present, path)
			})

			if !slices.Equal(got, test.want) || !errors.Is(err, test.err) {
				t.Fatalf("program = %q, %v, want %q, %v", got, err, test.want, test.err)
			}
		})
	}
}

func TestLinuxWindowStartsInAScopeOfItsOwn(t *testing.T) {
	t.Parallel()

	got := scopedArgs([]string{xdgTerminal, shellPath, scriptPath})

	want := []string{
		"--user", "--scope", "--collect", "--quiet",
		xdgTerminal, shellPath, scriptPath,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("arguments = %q, want %q", got, want)
	}
}

func TestLinuxDesktopAppRunsInATerminalOfScriptThatGivesTheExitCode(t *testing.T) {
	t.Parallel()

	got := desktopProgram([]string{"/opt/my claude", "--desktop", "--resume", "abc"})

	want := []string{
		"/usr/bin/script", "-q", "-e", "-c", "'/opt/my claude' '--desktop' '--resume' 'abc'",
		"/dev/null",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("program = %q, want %q", got, want)
	}
}

func TestLinuxWindowTakesTheMissingDisplayVariablesFromTheUserManager(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		own   []string
		shown string
		want  []string
		err   error
	}{
		{
			"from the manager",
			[]string{ownHome},
			"DISPLAY=:0\nSECRET=1\nXAUTHORITY=/run/x\n",
			[]string{ownHome, "DISPLAY=:0", "XAUTHORITY=/run/x"},
			nil,
		},
		{
			"own value stays",
			[]string{"WAYLAND_DISPLAY=wayland-1"},
			"WAYLAND_DISPLAY=wayland-0\n",
			[]string{"WAYLAND_DISPLAY=wayland-1"},
			nil,
		},
		{"no display", []string{ownHome}, "XAUTHORITY=/run/x\n", nil, errNoDesktop},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := withDisplay(test.own, test.shown)

			if !slices.Equal(got, test.want) || !errors.Is(err, test.err) {
				t.Fatalf("environment = %q, %v, want %q, %v", got, err, test.want, test.err)
			}
		})
	}
}
