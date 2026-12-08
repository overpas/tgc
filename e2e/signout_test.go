//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const signoutVerb = "signout"

func TestSignOutEndsTheSignInAndDeletesTheStoredItems(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err = errors.Join(
		err, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, err := setup.CombinedOutput()
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, setupOutput)
	}

	signout := new(exec.Cmd)
	signout.Path = binDir + "/tgc"
	signout.Args = []string{signout.Path, signoutVerb}

	signout.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)

	signedOut, signoutErr := signout.CombinedOutput()

	again := new(exec.Cmd)
	again.Path = binDir + "/tgc"
	again.Args = []string{again.Path, signoutVerb}

	again.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)

	nothing, againErr := again.CombinedOutput()

	run := new(exec.Cmd)
	run.Path = binDir + "/tgc"
	run.Args = []string{run.Path}

	run.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)

	runOutput, runErr := run.CombinedOutput()

	data, docErr := root.ReadFile(accountPath)
	_, tokenErr := root.Stat(botKeychainPath)
	_, sessionErr := root.Stat(".tgc-standin/keychain/account-session")

	var doc accountDoc

	err = errors.Join(signoutErr, againErr, docErr, json.Unmarshal(data, &doc))
	if err != nil || doc.SignedIn || tokenErr == nil || sessionErr == nil {
		t.Fatalf("sign-out: %v, signed in %v, token %v, session %v\n%s",
			err, doc.SignedIn, tokenErr, sessionErr, signedOut)
	}

	if !strings.Contains(string(signedOut), "Signed out.") ||
		!strings.Contains(string(signedOut), "tgc no longer starts at login") ||
		!strings.Contains(string(signedOut), "tgc setup") ||
		!strings.Contains(string(nothing), "nothing to sign out") {
		t.Fatalf("sign-out said %q, then %q", signedOut, nothing)
	}

	if runErr == nil || !strings.Contains(string(runOutput), "tgc setup") {
		t.Fatalf("tgc after sign-out = %v, want an error that tells to run setup first:\n%s",
			runErr, runOutput)
	}

	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path, setupVerb}

	second.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	second.Stdin = strings.NewReader("hunter2\n")

	setupAgain, setupErr := second.CombinedOutput()

	data, docErr = root.ReadFile(accountPath)
	token, tokenReadErr := root.ReadFile(botKeychainPath)

	var after accountDoc

	err = errors.Join(setupErr, docErr, tokenReadErr, json.Unmarshal(data, &after))
	if err != nil || len(after.Bots) != 1 || string(token) != botLogin {
		t.Fatalf("setup after sign-out: %v, bots %+v, token %q\n%s", err, after.Bots, token, setupAgain)
	}
}

func TestSignOutWhileTgcRunsAsksToStopIt(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err = errors.Join(
		err, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, err := setup.CombinedOutput()
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, setupOutput)
	}

	bot := newFakeBotAPI()
	defer bot.Close()

	outFile, err := root.Create("out.txt")
	if err != nil {
		t.Fatal(err)
	}

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)
	tgc.Stdout = outFile

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	bot.Say(mainChat, 0, ownerID, "/start")
	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.Contains(call.Text(), "/new")
	})

	signout := new(exec.Cmd)
	signout.Path = binDir + "/tgc"
	signout.Args = []string{signout.Path, signoutVerb}

	signout.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)

	output, signoutErr := signout.CombinedOutput()

	_, tokenErr := root.Stat(botKeychainPath)

	if signoutErr == nil || !strings.Contains(string(output), "Stop tgc first") || tokenErr != nil {
		t.Fatalf("signout = %v, token %v, want an error that asks to stop tgc:\n%s",
			signoutErr, tokenErr, output)
	}
}
