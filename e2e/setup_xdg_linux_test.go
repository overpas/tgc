//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSetupKeepsTheFoldersOfTheOwnerWhenTheTerminalSetsThem(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	configHome := filepath.Join(home, "owner-config")
	stateHome := filepath.Join(home, "owner-state")
	root, rootErr := os.OpenRoot(home)

	err := errors.Join(
		buildErr, rootErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+home+"/claude.log", "XDG_CONFIG_HOME="+configHome,
		"XDG_STATE_HOME="+stateHome,
	)

	t.Cleanup(func() {
		stop := new(exec.Cmd)
		stop.Path = binDir + "/" + serviceName
		stop.Args = []string{stop.Path, stopVerb, serviceTarget}
		stop.Env = env

		_ = stop.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, serviceTarget}
			probe.Env = env

			probeOutput, probeErr := probe.CombinedOutput()
			if probeErr != nil || strings.Contains(string(probeOutput), notLoadedText) {
				return
			}

			time.Sleep(100 * time.Millisecond)
		}
	})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	var statusOutput []byte

	for range 250 {
		status := new(exec.Cmd)
		status.Path = binDir + "/tgc"
		status.Args = []string{status.Path, verbStatus}
		status.Env = env

		statusOutput, _ = status.CombinedOutput()
		if strings.Contains(string(statusOutput), "runs in the background since") {
			break
		}

		time.Sleep(40 * time.Millisecond)
	}

	unit, unitErr := root.ReadFile(agentPath)
	_, logErr := root.Stat("owner-state/tgc/tgc.log")
	_, ownerUnitErr := root.Stat("owner-config/systemd/user/" + unitName)
	_, defaultLogErr := root.Stat(logFilePath)

	got := []any{
		unitErr, logErr,
		strings.Contains(string(unit), `Environment="XDG_CONFIG_HOME=`+configHome+`"`),
		strings.Contains(string(unit), `Environment="XDG_STATE_HOME=`+stateHome+`"`),
		errors.Is(ownerUnitErr, os.ErrNotExist), errors.Is(defaultLogErr, os.ErrNotExist),
		strings.Contains(string(statusOutput), "runs in the background since"),
		strings.Contains(string(statusOutput), filepath.Join(stateHome, "tgc", "tgc.log")),
	}

	want := []any{nil, nil, true, true, true, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: the unit in the folder that the manager reads, "+
			"and a tgc in the background that uses the log folder of the terminal\n%s\n%s\n%s",
			got, want, unit, setupOutput, statusOutput)
	}
}
