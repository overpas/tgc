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
		Command: systemd.Command{
			Program:     "/opt/tgc/tgc",
			Environment: map[string]string{"PATH": "/usr/bin", "TGC_BACKGROUND": "1"},
		},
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
		Command: systemd.Command{
			Program: `/home/me/dev "test" 100%/$bin\tgc`,
			Environment: map[string]string{
				"PATH":         "/a b:/c'd:/e$f",
				"TGC_API_HASH": `a"b'c\d%e`,
				"LANG":         "en_US.UTF-8",
				"MULTI":        "one\ntwo",
			},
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

	if err != nil || got.Program != service.Command.Program ||
		!maps.Equal(got.Environment, service.Command.Environment) {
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
		want   systemd.State
	}{
		{
			"a running unit",
			"LoadState=loaded\nActiveState=active\nSubState=running\nMainPID=4242\n",
			systemd.State{Loaded: true, Running: true},
		},
		{
			"a unit that starts",
			"LoadState=loaded\nActiveState=activating\nSubState=start\nMainPID=4243\n",
			systemd.State{Loaded: true, Running: true},
		},
		{
			"a unit that waits to start again",
			"LoadState=loaded\nActiveState=activating\nSubState=auto-restart\nMainPID=0\n",
			systemd.State{Loaded: true, Running: false},
		},
		{
			"a failed unit",
			"LoadState=loaded\nActiveState=failed\nSubState=failed\nMainPID=0\n",
			systemd.State{Loaded: true, Running: false},
		},
		{
			"a stopped unit",
			"LoadState=loaded\nActiveState=inactive\nSubState=dead\nMainPID=0\n",
			systemd.State{Loaded: false, Running: false},
		},
		{
			"a unit with no file",
			"LoadState=not-found\nActiveState=inactive\nSubState=dead\nMainPID=0\n",
			systemd.State{Loaded: false, Running: false},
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

const (
	annHome  = "/home/ann"
	annUnits = "/home/ann/.config/systemd/user"
)

func TestUserFolderChoosesTheFolderThatTheManagerReads(t *testing.T) {
	t.Parallel()

	const manager = "UnitPath=/home/ann/.config/systemd/user.control " +
		"/run/user/1000/systemd/user.control /home/ann/.config/systemd/user /etc/systemd/user " +
		"/home/ann/.local/share/systemd/user /usr/lib/systemd/user\n"

	cases := []struct {
		name      string
		output    string
		home      string
		preferred string
		want      string
		wantFound bool
	}{
		{
			"the folder of the terminal is on the path", manager, annHome,
			annUnits, annUnits, true,
		},
		{
			"the terminal sets another config folder", manager, annHome,
			"/home/ann/dotfiles/config/systemd/user", annUnits, true,
		},
		{
			"the manager reads the config folder of the terminal",
			"UnitPath=/home/ann/dotfiles/systemd/user /etc/systemd/user\n", annHome,
			"/home/ann/dotfiles/systemd/user", "/home/ann/dotfiles/systemd/user", true,
		},
		{
			"a home folder with a space",
			"UnitPath=/home/ann lee/.config/systemd/user /etc/systemd/user\n", "/home/ann lee",
			"/elsewhere/systemd/user", "/home/ann lee/.config/systemd/user", true,
		},
		{
			"no folder under the home folder", "UnitPath=/etc/systemd/user /usr/lib/systemd/user\n",
			annHome, annUnits, "", false,
		},
		{"no answer", "", annHome, annUnits, "", false},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, found := systemd.UserFolder(testCase.output, testCase.home, testCase.preferred)
			if got != testCase.want || found != testCase.wantFound {
				t.Fatalf("UserFolder() = %q, %v, want %q, %v", got, found, testCase.want, testCase.wantFound)
			}
		})
	}
}
