package deskwindow

import (
	"slices"
	"strings"
)

const (
	xdgTerminal   = "/usr/bin/xdg-terminal-exec"
	xTerminal     = "/usr/bin/x-terminal-emulator"
	scriptRunner  = "/usr/bin/script"
	errNoTerminal = openError("no default terminal was found")
	errNoDesktop  = openError("the desktop is not reachable")
)

func scopeArgs() []string {
	return []string{"--user", "--scope", "--collect", "--quiet"}
}

func terminalProgram(script string, exists func(path string) bool) ([]string, error) {
	switch {
	case exists(xdgTerminal):
		return []string{xdgTerminal, "/bin/sh", script}, nil
	case exists(xTerminal):
		return []string{xTerminal, "-e", "/bin/sh", script}, nil
	}

	return nil, errNoTerminal
}

func desktopProgram(command []string) []string {
	return []string{scriptRunner, "-q", "-e", "-c", quoteAll(command), "/dev/null"}
}

func scopedArgs(program []string) []string {
	return append(scopeArgs(), program...)
}

func displayNames() []string {
	return []string{
		"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "XDG_CURRENT_DESKTOP", "XDG_SESSION_TYPE",
		"DBUS_SESSION_BUS_ADDRESS",
	}
}

func valueOf(environment []string, name string) string {
	for _, entry := range slices.Backward(environment) {
		value, found := strings.CutPrefix(entry, name+"=")
		if found {
			return value
		}
	}

	return ""
}

func withDisplay(environment []string, shown string) ([]string, error) {
	result := slices.Clone(environment)
	manager := strings.Split(shown, "\n")

	for _, name := range displayNames() {
		value := valueOf(manager, name)
		if valueOf(result, name) == "" && value != "" {
			result = append(result, name+"="+value)
		}
	}

	if valueOf(result, "DISPLAY") == "" && valueOf(result, "WAYLAND_DISPLAY") == "" {
		return nil, errNoDesktop
	}

	return result, nil
}
