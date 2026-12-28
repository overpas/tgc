//go:build darwin

package main

const (
	removalList = "tgc removes this from the Mac:\n" +
		"- the start at login\n" +
		"- the hooks of tgc in the Claude Code settings\n" +
		"- the add-on of tgc in Claude Code, with its copy in the plugin folder\n" +
		"- the sign-in of tgc in Telegram\n" +
		"- the sign-in and the bot token in the keychain\n" +
		"- the files that Telegram sent to the sessions, in the project folders\n" +
		"- the folder of tgc with the state, the settings and the log\n"
	signedOutText = "Signed out. The sign-in and the bot token are deleted from this Mac. " +
		"tgc no longer starts at login. The bot, the Community and the groups stay. " +
		"Run tgc setup to sign in again."
	updateRunText = " Run tgc update at the Mac."
	keychainText  = "macOS can now ask for your login password up to two times, " +
		"once for each keychain item, so that the new tgc can read them. " +
		"Click \"Always Allow\" each time. A click on \"Allow\" makes macOS ask more often."
	voiceOfferInstall = "A yes installs whisper.cpp with Homebrew when it is missing, " +
		"and downloads the speech model"
	voiceInstallHint = "Install Homebrew (https://brew.sh), or install whisper.cpp yourself."
)

func updateSecretNotice(term terminal) error {
	return say(term, keychainText)
}
