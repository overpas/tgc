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

func TestSetupAsksAgainAfterWrongPassword(t *testing.T) {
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
	setup.Stdin = strings.NewReader("wrong\nhunter2\n")

	output, err := setup.CombinedOutput()
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, output)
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

	if strings.Count(string(output), "Two-step password") != 2 || !doc.SignedIn ||
		!strings.Contains(string(output), completeLine) {
		t.Fatalf("setup after a wrong password: signed in %v:\n%s", doc.SignedIn, output)
	}
}

func TestSetupContinuesFromStepsThatAreDone(t *testing.T) {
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

	state := `{"version":1,"ownerId":4242,"botUserName":"tgc_aaaaaa_bot",` +
		`"communityChannelId":0,"groupChannelId":1000,"groupAccessHash":31000,` +
		`"groupBotAdded":false,"mainLinked":false,` +
		`"projects":{}}`
	account := `{"twoStep":true,"twoStepPhrase":"hunter2","ownerId":4242,"botToken":"` + botLogin +
		`","signedIn":true,"nextId":1002,"bots":[{"userName":"tgc_aaaaaa_bot"}],` +
		`"groups":[{"id":1000,"accessHash":31000,"title":"tgc","about":"","forum":false,` +
		`"members":[],"admins":[],` +
		`"rights":[]}]}`

	err = errors.Join(
		root.MkdirAll(".tgc-standin/keychain", 0o750),
		root.MkdirAll("Library/Application Support/tgc", 0o750),
		root.WriteFile(accountPath, []byte(account), 0o600),
		root.WriteFile(botKeychainPath, []byte(botLogin), 0o600),
		root.WriteFile("Library/Application Support/tgc/state.json", []byte(state), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binary
	setup.Args = []string{binary, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	setup.Stdin = strings.NewReader("")

	output, err := setup.CombinedOutput()
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, output)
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

	if len(doc.Groups) != 1 || len(doc.Bots) != 1 || len(doc.Communities) != 1 ||
		!reflect.DeepEqual(doc.Groups[0].Members, []string{"tgc_aaaaaa_bot"}) ||
		len(doc.Communities[0].Chats) != 2 || !strings.Contains(string(output), completeLine) {
		t.Fatalf("after the continued setup: %+v, want the one group tgc used again:\n%s", doc, output)
	}
}
