//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	overlayReplace  = "Replace"
	embeddedKey     = "a1b2c3d4e5f60718293a4b5c6d7e8f90"
	embeddedIDHex   = "9385f2ecd7ce36201b"
	embeddedHashHex = "c282a5b280933279185e29390818ecf1c7d7f3b081946629185c2a3f0c1aeaa5"
	embeddedValues  = "package main\n\nconst (\n\tscrambleKey = \"" + embeddedKey + "\"\n" +
		"\tappIDScrambled = \"" + embeddedIDHex + "\"\n" +
		"\tappHashScrambled = \"" + embeddedHashHex + "\"\n)\n"
	embeddedID      = "271828182"
	embeddedHash    = "c0ffee5a1dbeefcafe0ddba11facade5"
	embeddedAccount = `{"twoStep":true,"twoStepPhrase":"hunter2","ownerId":4242,"appId":271828182,` +
		`"appHash":"c0ffee5a1dbeefcafe0ddba11facade5","botToken":"` + botLogin + `"}`
	overrideAccount = `{"twoStep":true,"twoStepPhrase":"hunter2","ownerId":4242,"appId":12345,` +
		`"appHash":"abcdef","botToken":"` + botLogin + `"}`
)

func TestReleaseBuildRunsWithEmbeddedAppIdentity(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	overlayDir := t.TempDir()
	valuesPath, valuesErr := filepath.Abs("../cmd/tgc/embedded_values.go")
	overlay, overlayErr := json.Marshal(map[string]map[string]string{
		overlayReplace: {valuesPath: overlayDir + "/values.go"},
	})

	valuesWriteErr := errors.Join(
		valuesErr, overlayErr,
		os.WriteFile(overlayDir+"/values.go", []byte(embeddedValues), 0o600),
		os.WriteFile(overlayDir+"/overlay.json", overlay, 0o600),
	)
	if valuesWriteErr != nil {
		t.Fatalf("overlay failed: %v", valuesWriteErr)
	}

	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-overlay", overlayDir+"/overlay.json", "-o", binDir+"/", "../cmd/tgc",
		"./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(embeddedAccount), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := serviceTarget

	env := append(
		os.Environ(), "HOME="+home, "TGC_API_ID=", "TGC_API_HASH=", "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		stopService := new(exec.Cmd)
		stopService.Path = binDir + "/" + serviceName
		stopService.Args = []string{stopService.Path, stopVerb, target}
		stopService.Env = env

		_ = stopService.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, target}
			probe.Env = env

			probeOutput, probeErr := probe.CombinedOutput()
			if probeErr != nil || strings.Contains(string(probeOutput), notLoadedText) {
				return
			}

			time.Sleep(100 * time.Millisecond)
		}
	})

	binRoot, binRootErr := os.OpenRoot(binDir)
	file, fileErr := binRoot.ReadFile("tgc")

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil || fileErr != nil || binRootErr != nil {
		t.Fatalf("setup failed: %v, %v, %v\n%s", setupErr, fileErr, binRootErr, setupOutput)
	}

	agent, agentErr := root.ReadFile(agentPath)

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	if agentErr != nil || strings.Contains(string(agent), "TGC_API_") {
		t.Fatalf("agent file error %v, want a file with no TGC_API_ entry:\n%s", agentErr, agent)
	}

	if bytes.Contains(file, []byte(embeddedID)) || bytes.Contains(file, []byte(embeddedHash)) {
		t.Fatal("the executable holds the app id or the app hash in plain text")
	}

	if len(picker.Buttons()) == 0 {
		t.Fatalf("the /new answer has no buttons: %v", picker)
	}
}

func TestAppIdentityVariablesOverrideEmbeddedOnes(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	overlayDir := t.TempDir()
	valuesPath, valuesErr := filepath.Abs("../cmd/tgc/embedded_values.go")
	overlay, overlayErr := json.Marshal(map[string]map[string]string{
		overlayReplace: {valuesPath: overlayDir + "/values.go"},
	})

	valuesWriteErr := errors.Join(
		valuesErr, overlayErr,
		os.WriteFile(overlayDir+"/values.go", []byte(embeddedValues), 0o600),
		os.WriteFile(overlayDir+"/overlay.json", overlay, 0o600),
	)
	if valuesWriteErr != nil {
		t.Fatalf("overlay failed: %v", valuesWriteErr)
	}

	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-overlay", overlayDir+"/overlay.json", "-o", binDir+"/", "../cmd/tgc",
		"./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(overrideAccount), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := serviceTarget

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		stopService := new(exec.Cmd)
		stopService.Path = binDir + "/" + serviceName
		stopService.Args = []string{stopService.Path, stopVerb, target}
		stopService.Env = env

		_ = stopService.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, target}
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
	agent, agentErr := root.ReadFile(agentPath)

	if setupErr != nil || agentErr != nil ||
		!strings.Contains(string(agent), fmt.Sprintf(agentVariableFmt, "TGC_API_ID", "12345")) ||
		!strings.Contains(string(agent), fmt.Sprintf(agentVariableFmt, "TGC_API_HASH", "abcdef")) {
		t.Fatalf("setup = %v, %v, want an agent file with both variables:\n%s\n%s",
			setupErr, agentErr, agent, setupOutput)
	}

	rerun := new(exec.Cmd)
	rerun.Path = binDir + "/tgc"
	rerun.Args = []string{rerun.Path, setupVerb}

	rerun.Env = append(slices.Clone(env), "TGC_API_ID=", "TGC_API_HASH=")
	rerun.Stdin = strings.NewReader("hunter2\n")

	rerunOutput, rerunErr := rerun.CombinedOutput()
	rerunAgent, rerunAgentErr := root.ReadFile(agentPath)

	if rerunErr != nil || rerunAgentErr != nil ||
		!strings.Contains(string(rerunAgent), fmt.Sprintf(agentVariableFmt, "TGC_API_ID", "12345")) ||
		!strings.Contains(string(rerunAgent), fmt.Sprintf(agentVariableFmt, "TGC_API_HASH", "abcdef")) {
		t.Fatalf("rerun = %v, %v, want the override kept in the agent file:\n%s\n%s",
			rerunErr, rerunAgentErr, rerunAgent, rerunOutput)
	}
}

func TestOneAppIdentityVariableDoesNotFallBackToEmbeddedOnes(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	overlayDir := t.TempDir()
	valuesPath, valuesErr := filepath.Abs("../cmd/tgc/embedded_values.go")
	overlay, overlayErr := json.Marshal(map[string]map[string]string{
		overlayReplace: {valuesPath: overlayDir + "/values.go"},
	})

	valuesWriteErr := errors.Join(
		valuesErr, overlayErr,
		os.WriteFile(overlayDir+"/values.go", []byte(embeddedValues), 0o600),
		os.WriteFile(overlayDir+"/overlay.json", overlay, 0o600),
	)
	if valuesWriteErr != nil {
		t.Fatalf("overlay failed: %v", valuesWriteErr)
	}

	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-overlay", overlayDir+"/overlay.json", "-o", binDir+"/tgc", "../cmd/tgc",
	)

	built, buildErr := build.CombinedOutput()
	if buildErr != nil {
		t.Fatalf("build failed: %v\n%s", buildErr, built)
	}

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+t.TempDir(), appEnvID, "TGC_API_HASH=")
	setup.Stdin = strings.NewReader("")

	output, setupErr := setup.CombinedOutput()

	if setupErr == nil || !strings.Contains(string(output), "must both be set") {
		t.Fatalf("setup = %v, want the notice that both variables must be set:\n%s", setupErr, output)
	}
}
