//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestUninstallWithDeleteRemovesAGroupThatSetupLeft(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", "./fakelaunchctl",
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	state := `{"version":1,"ownerId":4242,"botUserName":"tgc_aaaaaa_bot",` +
		`"communityChannelId":1001,"communityAccessHash":31031,` +
		`"group":{"channelId":1000,"accessHash":31000,"botAdded":true},"mainLinked":true,` +
		`"projects":{}}`
	account := `{"twoStep":true,"twoStepPhrase":"hunter2","ownerId":4242,"botToken":"` + botLogin +
		`","signedIn":true,"nextId":1002,"bots":[{"userName":"tgc_aaaaaa_bot"}],` +
		`"groups":[{"id":1000,"accessHash":31000,"title":"tgc · setup","about":"","forum":false,` +
		`"members":["tgc_aaaaaa_bot"],"admins":[],"rights":[]}],` +
		`"communities":[{"id":1001,"title":"Claude Code","chats":[` +
		`{"kind":"group","id":1000,"userName":""},` +
		`{"kind":"bot","id":0,"userName":"tgc_aaaaaa_bot"}]}]}`

	err := errors.Join(
		buildErr, rootErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/fakelaunchctl", binDir+"/launchctl"),
		root.MkdirAll(".tgc-standin/keychain", 0o750),
		root.MkdirAll("Library/Application Support/tgc", 0o750),
		root.WriteFile(accountPath, []byte(account), 0o600),
		root.WriteFile(botKeychainPath, []byte(botLogin), 0o600),
		root.WriteFile(sessionKeychainPath, []byte("session"), 0o600),
		root.WriteFile(statePath, []byte(state), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	uninstall := new(exec.Cmd)
	uninstall.Path = binDir + "/tgc"
	uninstall.Args = []string{uninstall.Path, uninstallVerb}

	uninstall.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash,
		"TGC_STANDIN_LAUNCHCTL="+binDir+"/launchctl", "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)
	uninstall.Stdin = strings.NewReader("yes\ndelete\n")

	output, uninstallErr := uninstall.CombinedOutput()

	data, docErr := root.ReadFile(accountPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	got := []any{
		uninstallErr, docErr, jsonErr, len(doc.Groups), len(doc.Communities), len(doc.Bots),
		strings.Contains(string(output), "- the setup group of tgc"),
	}

	want := []any{nil, nil, nil, 0, 0, 0, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nuninstall:\n%s", got, want, output)
	}
}
