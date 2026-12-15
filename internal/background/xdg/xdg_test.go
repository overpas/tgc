package xdg_test

import (
	"maps"
	"testing"

	"github.com/overpas/tgc/internal/background/xdg"
)

const stateFolder = "/var/me"

func TestStateHomeFollowsTheStateFolderOfTheOwner(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		state string
		want  string
	}{
		{"an absolute state folder", "/var/me/state", "/var/me/state"},
		{"a relative state folder", "state", "/home/me/.local/state"},
		{"no state folder", "", "/home/me/.local/state"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := xdg.StateHome("/home/me", tc.state); got != tc.want {
				t.Fatalf("StateHome() = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestVariablesGiveOnlyTheAbsoluteFolders(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		config, state string
		want          map[string]string
	}{
		{
			"both absolute", "/etc/me", stateFolder,
			map[string]string{"XDG_CONFIG_HOME": "/etc/me", "XDG_STATE_HOME": stateFolder},
		},
		{"only the state folder", "", stateFolder, map[string]string{"XDG_STATE_HOME": stateFolder}},
		{"a relative config folder", "conf", "", map[string]string{}},
		{"none", "", "", map[string]string{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := xdg.Variables(tc.config, tc.state); !maps.Equal(got, tc.want) {
				t.Fatalf("Variables() = %v, want %v", got, tc.want)
			}
		})
	}
}
