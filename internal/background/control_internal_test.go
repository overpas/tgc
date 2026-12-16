//go:build darwin

package background

import "testing"

const printRunning = `gui/502/com.apple.Finder = {
	active count = 7
	path = /System/Library/LaunchAgents/com.apple.Finder.plist
	type = LaunchAgent
	state = running
	bundle id = com.apple.finder

	program = /System/Library/CoreServices/Finder.app/Contents/MacOS/Finder

	domain = gui/502 [100025]
	exit timeout = 5
	runs = 1
	pid = 689
	immediate reason = non-ipc demand
	last exit code = (never exited)

	semaphores = {
		successful exit => 0
	}

	dynamic endpoints = {
		"com.apple.finder.ServiceProvider" = {
			port = 0x71203
			active = 1
		}
	}
}
`

const printNotRunning = `gui/502/com.apple.quicklook = {
	active count = 0
	path = /System/Library/LaunchAgents/com.apple.quicklook.plist
	type = LaunchAgent
	state = not running

	program = /System/Library/Frameworks/QuickLook.framework/Resources/quicklookd.app

	domain = gui/502 [100025]
	exit timeout = 5
	runs = 0
	last exit code = (never exited)
}
`

const printStarting = `gui/502/com.tgc.probe = {
	active count = 0
	path = /private/tmp/probe.plist
	type = LaunchAgent
	state = xpcproxy

	program = /bin/sleep
	domain = gui/502 [100025]
	runs = 1
	pid = 54029
}
`

func TestParseStateReadsTheOutputOfLaunchctlPrint(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		output string
		want   State
	}{
		{"a running service", printRunning, State{Loaded: true, Running: true}},
		{"a service that does not run", printNotRunning, State{Loaded: true, Running: false}},
		{"a service that starts", printStarting, State{Loaded: true, Running: true}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := parseState(tc.output); got != tc.want {
				t.Fatalf("parseState() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
