//go:build e2e

package e2e_test

const (
	unitName            = "tgc.service"
	tgcFolderPath       = ".config/tgc"
	agentPath           = ".config/systemd/user/" + unitName
	logFolderPath       = ".local/state/tgc"
	logFilePath         = logFolderPath + "/tgc.log"
	fakeServiceDir      = "./fakesystemctl"
	fakeServiceName     = "fakesystemctl"
	serviceName         = "systemctl"
	serviceSwitch       = "TGC_STANDIN_SYSTEMCTL"
	slowExitEnv         = "FAKESYSTEMCTL_SLOW_EXIT"
	refuseEnv           = "FAKESYSTEMCTL_REFUSE"
	refuseInspect       = "show"
	refuseStop          = "stop"
	inspectVerb         = refuseInspect
	stopVerb            = refuseStop
	runningText         = "SubState=running"
	notRunningText      = "SubState=dead"
	pidPattern          = `MainPID=(\d+)`
	notLoadedExit       = 0
	notLoadedText       = "ActiveState=inactive"
	stopRecordPath      = ".tgc-standin/systemd/" + unitName + ".stop"
	agentProgramFmt     = `ExecStart="%s"`
	agentVariableFmt    = `Environment="%s=%s"`
	agentPathStart      = `Environment="PATH=`
	serviceTarget       = unitName
	turnOffWords        = "systemctl --user disable --now " + unitName
	availableMessage    = "tgc 0.2.0 is available. Run tgc update on this computer."
	passwordPromptNamed = false
)
