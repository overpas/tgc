//go:build e2e

package e2e_test

const (
	launchLabel         = "com.github.overpas.tgc"
	tgcFolderPath       = "Library/Application Support/tgc"
	agentPath           = "Library/LaunchAgents/" + launchLabel + ".plist"
	logFolderPath       = "Library/Logs/tgc"
	logFilePath         = logFolderPath + "/tgc.log"
	fakeServiceDir      = "./fakelaunchctl"
	fakeServiceName     = "fakelaunchctl"
	serviceName         = "launchctl"
	serviceSwitch       = "TGC_STANDIN_LAUNCHCTL"
	slowExitEnv         = "FAKELAUNCHCTL_SLOW_EXIT"
	refuseEnv           = "FAKELAUNCHCTL_REFUSE"
	refuseInspect       = "print"
	refuseStop          = "bootout"
	inspectVerb         = refuseInspect
	stopVerb            = refuseStop
	runningText         = "state = running"
	notRunningText      = "state = not running"
	pidPattern          = `pid = (\d+)`
	notLoadedExit       = 113
	notLoadedText       = "Could not find service"
	stopRecordPath      = ".tgc-standin/launchd/" + launchLabel + ".bootout"
	agentProgramFmt     = "<string>%s</string>"
	agentVariableFmt    = "<key>%s</key>\n<string>%s</string>"
	agentPathStart      = "<key>PATH</key>\n<string>"
	serviceTarget       = "gui/0/" + launchLabel
	turnOffWords        = "System Settings (General, Login Items & Extensions)"
	availableMessage    = "tgc 0.2.0 is available. Run tgc update at the Mac."
	passwordPromptNamed = true
)
