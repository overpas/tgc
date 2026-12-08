//go:build e2e

package e2e_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	botLogin        = "123456:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	setupVerb       = "setup"
	accountPath     = ".tgc-standin/account.json"
	botKeychainPath = ".tgc-standin/keychain/bot-token"
	settingsPath    = "Library/Application Support/tgc/settings"
	statePath       = "Library/Application Support/tgc/state.json"
	completeLine    = "Setup is complete. tgc runs in the background and starts at each login."
	twoStepOn       = `{"twoStep":true,"twoStepPhrase":"hunter2","ownerId":4242,"botToken":"` +
		botLogin + `"}`
	twoStepOff = `{"twoStep":false,"ownerId":4242,"botToken":"` + botLogin + `"}`
)

func TestSetupShowsQRCodeAndKeepsSecretsOut(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(t.TempDir(), "tgc")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binary, "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}

	err = root.MkdirAll(".tgc-standin", 0o750)
	if err != nil {
		t.Fatal(err)
	}

	err = root.WriteFile(accountPath, []byte(twoStepOn), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binary
	setup.Args = []string{binary, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	setup.Stdin = strings.NewReader("hunter2\n")

	output, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, output)
	}

	if !strings.Contains(string(output), "▀") ||
		!strings.Contains(string(output), "Link Desktop Device") {
		t.Fatalf("setup showed no QR code:\n%s", output)
	}

	if strings.Contains(string(output), "hunter2") || strings.Contains(string(output), botLogin) {
		t.Fatalf("setup printed a secret:\n%s", output)
	}

	if !strings.Contains(string(output), completeLine) ||
		!strings.Contains(string(output), "Main chat: https://t.me/tgc_") {
		t.Fatalf("setup did not end with the complete line and the link:\n%s", output)
	}

	settings, err := root.ReadFile(settingsPath)
	if err != nil || string(settings) != "folders: 10\n" {
		t.Fatalf("settings = %q, %v", settings, err)
	}

	token, err := root.ReadFile(botKeychainPath)
	if err != nil || string(token) != botLogin {
		t.Fatalf("keychain token = %q, %v", token, err)
	}
}

func TestSetupMakesBotCommunityAndGroup(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(t.TempDir(), "tgc")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binary, "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}

	err = root.MkdirAll(".tgc-standin", 0o750)
	if err != nil {
		t.Fatal(err)
	}

	err = root.WriteFile(accountPath, []byte(twoStepOn), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binary
	setup.Args = []string{binary, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	setup.Stdin = strings.NewReader("hunter2\n")

	output, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, output)
	}

	data, err := root.ReadFile(accountPath)
	if err != nil {
		t.Fatal(err)
	}

	var doc accountDoc

	err = json.Unmarshal(data, &doc)
	if err != nil {
		t.Fatal(err)
	}

	if len(doc.Bots) != 1 || !strings.HasPrefix(doc.Bots[0].UserName, "tgc_") ||
		len(doc.Groups) != 1 || len(doc.Communities) != 1 {
		t.Fatalf("account = %+v, want one bot, one group and one Community", doc)
	}

	wantGroups := []docGroup{{
		ID: doc.Groups[0].ID, AccessHash: doc.Groups[0].AccessHash, Title: "tgc",
		About: doc.Groups[0].About, Forum: false,
		Members: []string{doc.Bots[0].UserName}, Admins: []string{}, Rights: []string{},
	}}

	if !reflect.DeepEqual(doc.Groups, wantGroups) {
		t.Fatalf("groups = %+v, want the plain group tgc with the bot as a member", doc.Groups)
	}

	wantChats := []docChat{
		{Kind: "group", ID: doc.Groups[0].ID, UserName: ""},
		{Kind: "bot", ID: 0, UserName: doc.Bots[0].UserName},
	}

	if doc.Communities[0].Title != "Claude Code" ||
		!reflect.DeepEqual(doc.Communities[0].Chats, wantChats) {
		t.Fatalf("communities = %+v, want the group first, then the Main chat", doc.Communities)
	}
}

func TestSetupStopsWithoutTwoStepPassword(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(t.TempDir(), "tgc")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binary, "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}

	err = root.MkdirAll(".tgc-standin", 0o750)
	if err != nil {
		t.Fatal(err)
	}

	err = root.WriteFile(accountPath, []byte(twoStepOff), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binary
	setup.Args = []string{binary, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	setup.Stdin = strings.NewReader("")

	output, setupErr := setup.CombinedOutput()

	data, err := root.ReadFile(accountPath)
	if err != nil {
		t.Fatal(err)
	}

	var doc accountDoc

	err = json.Unmarshal(data, &doc)
	if err != nil {
		t.Fatal(err)
	}

	_, tokenErr := root.Stat(botKeychainPath)

	if setupErr == nil || !strings.Contains(string(output), "two-step password") {
		t.Fatalf("setup = %v, want an error that names the two-step password:\n%s", setupErr, output)
	}

	if len(doc.Bots) != 0 || len(doc.Communities) != 0 || tokenErr == nil {
		t.Fatalf("setup made %+v, want nothing before the check", doc)
	}
}

func TestSecondSetupMakesNothingNew(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(t.TempDir(), "tgc")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binary, "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}

	err = root.MkdirAll(".tgc-standin", 0o750)
	if err != nil {
		t.Fatal(err)
	}

	err = root.WriteFile(accountPath, []byte(twoStepOn), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	first := new(exec.Cmd)
	first.Path = binary
	first.Args = []string{binary, setupVerb}

	first.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	first.Stdin = strings.NewReader("hunter2\n")

	firstOutput, firstErr := first.CombinedOutput()

	second := new(exec.Cmd)
	second.Path = binary
	second.Args = []string{binary, setupVerb}

	second.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	second.Stdin = strings.NewReader("")

	secondOutput, secondErr := second.CombinedOutput()
	if firstErr != nil || secondErr != nil {
		t.Fatalf("setup failed: %v, %v\n%s\n%s", firstErr, secondErr, firstOutput, secondOutput)
	}

	data, err := root.ReadFile(accountPath)
	if err != nil {
		t.Fatal(err)
	}

	var doc accountDoc

	err = json.Unmarshal(data, &doc)
	if err != nil {
		t.Fatal(err)
	}

	if len(doc.Bots) != 1 || len(doc.Groups) != 1 || len(doc.Communities) != 1 ||
		len(doc.Communities[0].Chats) != 2 {
		t.Fatalf("after two setups: %+v, want one bot, one group and one Community", doc)
	}

	if !strings.Contains(string(secondOutput), completeLine) {
		t.Fatalf("second setup did not complete:\n%s", secondOutput)
	}
}

func TestSetupNeedsAppIdentity(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(t.TempDir(), "tgc")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binary, "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	setup := new(exec.Cmd)
	setup.Path = binary
	setup.Args = []string{binary, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+t.TempDir(), "TGC_API_ID=", "TGC_API_HASH=")
	setup.Stdin = strings.NewReader("")

	output, setupErr := setup.CombinedOutput()

	if setupErr == nil || !strings.Contains(string(output), "TGC_API_ID") {
		t.Fatalf("setup = %v, want a message that names TGC_API_ID:\n%s", setupErr, output)
	}
}
