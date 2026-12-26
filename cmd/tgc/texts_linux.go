//go:build linux

package main

const (
	removalList = "tgc removes this from this computer:\n" +
		"- the start at login\n" +
		"- the hooks of tgc in the Claude Code settings\n" +
		"- the add-on of tgc in Claude Code, with its copy in the plugin folder\n" +
		"- the sign-in of tgc in Telegram\n" +
		"- the sign-in and the bot token in the secret store\n" +
		"- the files that Telegram sent to the sessions, in the project folders\n" +
		"- the folder of tgc with the state, the settings and the log\n"
	signedOutText = "Signed out. The sign-in and the bot token are deleted from this computer. " +
		"tgc no longer starts at login. The bot, the Community and the groups stay. " +
		"Run tgc setup to sign in again."
	updateRunText     = " Run tgc update on this computer."
	voiceOfferInstall = "A yes installs no program, names the missing ones " +
		"and downloads the speech model"
	voiceInstallHint = "On Debian and Ubuntu the packages are whisper.cpp, ffmpeg and " +
		"espeak-ng; on Fedora whisper-cpp, ffmpeg and espeak-ng."
)

func updateSecretNotice(terminal) error {
	return nil
}
