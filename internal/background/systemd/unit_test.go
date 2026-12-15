package systemd_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/overpas/tgc/internal/background/systemd"
)

const stateLog = "/home/me/.local/state/tgc/tgc.log"

func TestRenderWritesEachKeyOfTheUnit(t *testing.T) {
	t.Parallel()

	service := systemd.Service{
		Program:     "/opt/tgc/tgc",
		Environment: map[string]string{"PATH": "/usr/bin", "TGC_BACKGROUND": "1"},
		LogPath:     stateLog,
		RestartWait: 5,
		StopWait:    30,
	}

	text := string(systemd.Render(service))

	for _, want := range []string{
		"StartLimitIntervalSec=0\n",
		`ExecStart="/opt/tgc/tgc"` + "\n",
		`Environment="PATH=/usr/bin"` + "\n",
		`Environment="TGC_BACKGROUND=1"` + "\n",
		"Restart=on-failure\n",
		"RestartSec=5\n",
		"TimeoutStopSec=30\n",
		"KillMode=mixed\n",
		"StandardOutput=append:/home/me/.local/state/tgc/tgc.log\n",
		"StandardError=append:/home/me/.local/state/tgc/tgc.log\n",
		"[Install]\nWantedBy=default.target\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Render() = %s\nwant it to hold %q", text, want)
		}
	}
}

func TestRenderEscapesValuesAndParseReadsThemBack(t *testing.T) {
	t.Parallel()

	service := systemd.Service{
		Program: `/home/me/dev "test" 100%/$bin\tgc`,
		Environment: map[string]string{
			"PATH":         "/a b:/c'd:/e$f",
			"TGC_API_HASH": `a"b'c\d%e`,
			"LANG":         "en_US.UTF-8",
			"MULTI":        "one\ntwo",
		},
		LogPath:     "/home/me/100%/tgc.log",
		RestartWait: 5,
		StopWait:    30,
	}

	text := string(systemd.Render(service))
	got, err := systemd.Parse([]byte(text))

	if !strings.Contains(text, `ExecStart="/home/me/dev \"test\" 100%%/$$bin\\tgc"`) ||
		!strings.Contains(text, "append:/home/me/100%%/tgc.log") {
		t.Fatalf("Render() = %s\nwant the special characters escaped", text)
	}

	if err != nil || got.Program != service.Program ||
		!maps.Equal(got.Environment, service.Environment) {
		t.Fatalf("Parse() = %+v, %v, want the service that Render wrote", got, err)
	}
}

func TestParseRefusesWhatIsNoUnitFile(t *testing.T) {
	t.Parallel()

	_, noProgramErr := systemd.Parse([]byte("[Service]\nRestart=on-failure\n"))
	_, unquotedErr := systemd.Parse([]byte("ExecStart=/opt/tgc/tgc\n"))
	_, emptyErr := systemd.Parse(nil)

	if noProgramErr == nil || unquotedErr == nil || emptyErr == nil {
		t.Fatalf("Parse() errors = %v, %v, %v, want an error for each",
			noProgramErr, unquotedErr, emptyErr)
	}
}

func TestParseShowReadsTheOutputOfSystemctlShow(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		output string
		want   systemd.Status
	}{
		{
			"a running unit",
			"LoadState=loaded\nActiveState=active\nSubState=running\nMainPID=4242\n",
			systemd.Status{Loaded: true, Running: true},
		},
		{
			"a unit that starts",
			"LoadState=loaded\nActiveState=activating\nSubState=start\nMainPID=4243\n",
			systemd.Status{Loaded: true, Running: true},
		},
		{
			"a unit that waits to start again",
			"LoadState=loaded\nActiveState=activating\nSubState=auto-restart\nMainPID=0\n",
			systemd.Status{Loaded: true, Running: false},
		},
		{
			"a failed unit",
			"LoadState=loaded\nActiveState=failed\nSubState=failed\nMainPID=0\n",
			systemd.Status{Loaded: true, Running: false},
		},
		{
			"a stopped unit",
			"LoadState=loaded\nActiveState=inactive\nSubState=dead\nMainPID=0\n",
			systemd.Status{Loaded: false, Running: false},
		},
		{
			"a unit with no file",
			"LoadState=not-found\nActiveState=inactive\nSubState=dead\nMainPID=0\n",
			systemd.Status{Loaded: false, Running: false},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := systemd.ParseShow(tc.output); got != tc.want {
				t.Fatalf("ParseShow() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLogPathFollowsTheStateFolder(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		state string
		want  string
	}{
		{"an absolute state folder", "/var/me/state", "/var/me/state/tgc/tgc.log"},
		{"a relative state folder", "state", stateLog},
		{"no state folder", "", stateLog},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := systemd.LogPath("/home/me", tc.state); got != tc.want {
				t.Fatalf("LogPath() = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestUnitPathFollowsTheConfigFolder(t *testing.T) {
	t.Parallel()

	absolute := systemd.UnitPath("/home/me", "/etc/me", "tgc.service")
	relative := systemd.UnitPath("/home/me", "conf", "tgc.service")
	unset := systemd.UnitPath("/home/me", "", "tgc.service")

	if absolute != "/etc/me/systemd/user/tgc.service" ||
		relative != "/home/me/.config/systemd/user/tgc.service" || unset != relative {
		t.Fatalf("UnitPath() = %s, %s, %s", absolute, relative, unset)
	}
}
