//go:build darwin

package main

import "testing"

func TestMacTextsStayAsTheyWere(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		got  string
		want string
	}{
		{"the removal list", removalList, "tgc removes this from the Mac:\n" +
			"- the start at login\n" +
			"- the hooks of tgc in the Claude Code settings\n" +
			"- the add-on of tgc in Claude Code, with its copy in the plugin folder\n" +
			"- the sign-in of tgc in Telegram\n" +
			"- the sign-in and the bot token in the keychain\n" +
			"- the files that Telegram sent to the sessions, in the project folders\n" +
			"- the folder of tgc with the state, the settings and the log\n"},
		{
			"the sign-out text", signedOutText,
			"Signed out. The sign-in and the bot token are deleted from this Mac. " +
				"tgc no longer starts at login. The bot, the Community and the groups stay. " +
				"Run tgc setup to sign in again.",
		},
		{"the update hint", updateRunText, " Run tgc update at the Mac."},
		{
			"the keychain text", keychainText,
			"macOS can now ask for your login password up to two times, " +
				"once for each keychain item, so that the new tgc can read them. " +
				"Click \"Always Allow\" each time. A click on \"Allow\" makes macOS ask more often.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if tc.got != tc.want {
				t.Fatalf("text = %q, want %q", tc.got, tc.want)
			}
		})
	}
}
