//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	otherHookSettings = `{"hooks":{"Stop":[{"hooks":[{"type":"command",` +
		`"command":"/usr/bin/other-tool stop"}]}]}}`
	deskOffLine = "Desk sessions are off. Run tgc setup to turn them on."
	settingsRel = ".claude/settings.json"

	approvalsReloadLine = "Sessions that are open now show permission buttons in Telegram " +
		"after a new start of the session."
)

func TestDeskHooksSetupAddsOneHookForEachEventAndKeepsTheHooksOfOtherTools(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	program, programErr := filepath.EvalSymlinks(binDir + "/tgc")

	err := errors.Join(buildErr, rootErr, programErr)
	if err == nil {
		err = errors.Join(
			root.MkdirAll(".tgc-standin", 0o750),
			root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
			root.MkdirAll(".claude", 0o750),
			root.WriteFile(settingsRel, []byte(otherHookSettings), 0o600),
		)
	}

	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	for range 2 {
		setup := new(exec.Cmd)
		setup.Path = binDir + "/tgc"
		setup.Args = []string{setup.Path, setupVerb}

		setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
		setup.Stdin = strings.NewReader("hunter2\n")

		output, setupErr := setup.CombinedOutput()
		if setupErr != nil || !strings.Contains(string(output), approvalsReloadLine) {
			t.Fatalf("setup failed: %v\n%s", setupErr, output)
		}
	}

	data, readErr := root.ReadFile(settingsRel)

	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}

	jsonErr := json.Unmarshal(data, &doc)
	if readErr != nil || jsonErr != nil {
		t.Fatalf("settings = %q, %v, %v", data, readErr, jsonErr)
	}

	wanted := map[string]string{
		"UserPromptSubmit": `"` + program + `" hook`, "PreToolUse": `"` + program + `" hook`,
		"MessageDisplay": `"` + program + `" hook`, "Stop": `"` + program + `" hook`,
		"SessionEnd": `"` + program + `" hook`, "Notification": `"` + program + `" hook`,
		"PostToolUse": `"` + program + `" hook`, "PermissionRequest": `"` + program + `" hook ask`,
	}

	for event, command := range wanted {
		ours := 0
		timeout := 0

		for _, group := range doc.Hooks[event] {
			for _, hook := range group.Hooks {
				if strings.HasPrefix(hook.Command, `"`+program+`"`) {
					ours++

					if hook.Command == command {
						timeout = hook.Timeout
					}
				}
			}
		}

		wantTimeout := 10
		if event == "PermissionRequest" {
			wantTimeout = 86400
		}

		if ours != 1 || timeout != wantTimeout {
			t.Fatalf(
				"event %s has %d hooks of tgc with the timeout %d, want 1 with %d\n%s",
				event, ours, timeout, wantTimeout, data,
			)
		}
	}

	if !strings.Contains(string(data), "/usr/bin/other-tool stop") || len(doc.Hooks["Stop"]) != 2 {
		t.Fatalf("the hook of another tool did not stay:\n%s", data)
	}
}

func TestDeskHooksMissingGiveANoticeAtStartAndInStatusAndChangeNothing(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := errors.Join(buildErr, rootErr)
	if err == nil {
		err = errors.Join(
			root.MkdirAll(".tgc-standin", 0o750),
			root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		)
	}

	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	env := slices.Concat(os.Environ(), []string{"HOME=" + home, appEnvID, appEnvHash})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	byHand := []byte(`{"theme":"dark"}`)

	err = root.WriteFile(settingsRel, byHand, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	statusOutput, statusErr := status.CombinedOutput()

	bot := newFakeBotAPI()

	defer bot.Close()

	outFile, outErr := root.Create("out.txt")
	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = slices.Concat(env, []string{"TGC_STANDIN_BOT_API=" + bot.URL()})
	tgc.Stdout = outFile

	err = errors.Join(outErr, tgc.Start())
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	started := ""

	for range 500 {
		data, _ := root.ReadFile("out.txt")
		started = string(data)

		if strings.Contains(started, deskOffLine) {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	after, afterErr := root.ReadFile(settingsRel)

	if statusErr != nil || !strings.Contains(string(statusOutput), deskOffLine) ||
		!strings.Contains(started, deskOffLine) || afterErr != nil || string(after) != string(byHand) {
		t.Fatalf(
			"status = %q, %v\nstart = %q\nsettings = %q, %v",
			statusOutput, statusErr, started, after, afterErr,
		)
	}
}

func TestDeskHooksUninstallRemovesOnlyTheHooksOfTgc(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := errors.Join(buildErr, rootErr)
	if err == nil {
		err = errors.Join(
			root.MkdirAll(".tgc-standin", 0o750),
			root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
			root.MkdirAll(".claude", 0o750),
			root.WriteFile(settingsRel, []byte(otherHookSettings), 0o600),
		)
	}

	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	env := slices.Concat(os.Environ(), []string{"HOME=" + home, appEnvID, appEnvHash})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	uninstall := new(exec.Cmd)
	uninstall.Path = binDir + "/tgc"
	uninstall.Args = []string{uninstall.Path, uninstallVerb}
	uninstall.Env = env
	uninstall.Stdin = strings.NewReader("yes\n\n")

	uninstallOutput, uninstallErr := uninstall.CombinedOutput()
	data, readErr := root.ReadFile(settingsRel)

	var doc struct {
		Hooks map[string][]json.RawMessage `json:"hooks"`
	}

	jsonErr := json.Unmarshal(data, &doc)

	if uninstallErr != nil || readErr != nil || jsonErr != nil ||
		!strings.Contains(string(uninstallOutput), "the hooks of tgc in the Claude Code settings") ||
		len(doc.Hooks) != 1 || len(doc.Hooks["Stop"]) != 1 ||
		!strings.Contains(string(data), "/usr/bin/other-tool stop") ||
		strings.Contains(string(data), "tgc") {
		t.Fatalf(
			"uninstall = %v\n%s\nsettings = %q, %v, %v",
			uninstallErr, uninstallOutput, data, readErr, jsonErr,
		)
	}
}

func TestDeskHooksUninstallWithAnInvalidSettingsFileStillRemovesTheOtherParts(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := errors.Join(buildErr, rootErr)
	if err == nil {
		err = errors.Join(
			root.MkdirAll(".tgc-standin", 0o750),
			root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		)
	}

	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	env := slices.Concat(os.Environ(), []string{"HOME=" + home, appEnvID, appEnvHash})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	const broken = "{not json"

	writeErr := root.WriteFile(settingsRel, []byte(broken), 0o600)

	uninstall := new(exec.Cmd)
	uninstall.Path = binDir + "/tgc"
	uninstall.Args = []string{uninstall.Path, uninstallVerb}
	uninstall.Env = env
	uninstall.Stdin = strings.NewReader("yes\n\n")

	uninstallOutput, uninstallErr := uninstall.CombinedOutput()
	data, readErr := root.ReadFile(settingsRel)
	_, sessionErr := root.Stat(sessionKeychainPath)

	if writeErr != nil || uninstallErr != nil || readErr != nil || string(data) != broken ||
		!errors.Is(sessionErr, os.ErrNotExist) ||
		!strings.Contains(string(uninstallOutput), "Cannot remove the hooks of tgc") {
		t.Fatalf(
			"uninstall = %v\n%s\nsettings = %q, %v, session file = %v",
			uninstallErr, uninstallOutput, data, readErr, sessionErr,
		)
	}
}
