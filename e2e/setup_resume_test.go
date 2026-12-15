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
		`"communityChannelId":0,` +
		`"group":{"channelId":1000,"accessHash":31000,"botAdded":false},"mainLinked":false,` +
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

	wantChats := []docChat{{Kind: botChatKind, ID: 0, UserName: "tgc_aaaaaa_bot"}}

	if len(doc.Groups) != 0 || len(doc.Bots) != 1 || len(doc.Communities) != 1 ||
		!reflect.DeepEqual(doc.Communities[0].Chats, wantChats) ||
		!strings.Contains(string(output), completeLine) {
		t.Fatalf("after the continued setup: %+v, want the Main chat only and no group:\n%s", doc, output)
	}

	savedState, err := root.ReadFile(statePath)

	var saved struct {
		Group struct {
			ChannelID int64 `json:"channelId"`
		} `json:"group"`
	}

	stateErr := errors.Join(err, json.Unmarshal(savedState, &saved))
	if stateErr != nil || saved.Group.ChannelID != 0 {
		t.Fatalf("state = %s, %v, want no setup group", savedState, stateErr)
	}
}

func TestSetupKeepsTheServiceGroupWhenTelegramRefusesItsDeletion(t *testing.T) {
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
		`"communityChannelId":1001,"communityAccessHash":31031,` +
		`"group":{"channelId":1000,"accessHash":31000,"botAdded":true},"mainLinked":true,` +
		`"projects":{}}`
	refusedAccount := `{"twoStep":true,"twoStepPhrase":"hunter2","ownerId":4242,` +
		`"botToken":"` + botLogin +
		`","signedIn":true,"nextId":1002,"bots":[{"userName":"tgc_aaaaaa_bot"}],` +
		`"groups":[{"id":1000,"accessHash":31000,"title":"tgc","about":"","forum":false,` +
		`"members":["tgc_aaaaaa_bot"],"admins":[],"rights":[],"undeletable":true}],` +
		`"communities":[{"id":1001,"title":"Claude Code","chats":[` +
		`{"kind":"group","id":1000,"userName":""},` +
		`{"kind":"bot","id":0,"userName":"tgc_aaaaaa_bot"}]}]}`
	deletableAccount := `{"twoStep":true,"twoStepPhrase":"hunter2","ownerId":4242,` +
		`"botToken":"` + botLogin +
		`","signedIn":true,"nextId":1002,"bots":[{"userName":"tgc_aaaaaa_bot"}],` +
		`"groups":[{"id":1000,"accessHash":31000,"title":"tgc","about":"","forum":false,` +
		`"members":["tgc_aaaaaa_bot"],"admins":[],"rights":[],"undeletable":false}],` +
		`"communities":[{"id":1001,"title":"Claude Code","chats":[` +
		`{"kind":"group","id":1000,"userName":""},` +
		`{"kind":"bot","id":0,"userName":"tgc_aaaaaa_bot"}]}]}`

	err = errors.Join(
		root.MkdirAll(".tgc-standin/keychain", 0o750),
		root.MkdirAll("Library/Application Support/tgc", 0o750),
		root.WriteFile(accountPath, []byte(refusedAccount), 0o600),
		root.WriteFile(botKeychainPath, []byte(botLogin), 0o600),
		root.WriteFile(statePath, []byte(state), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	first := new(exec.Cmd)
	first.Path = binary
	first.Args = []string{binary, setupVerb}

	first.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	first.Stdin = strings.NewReader("")

	firstOutput, firstErr := first.CombinedOutput()
	keptState, keptStateErr := root.ReadFile(statePath)
	keptData, keptDataErr := root.ReadFile(accountPath)

	var kept accountDoc

	var keptSaved struct {
		Group struct {
			ChannelID int64 `json:"channelId"`
		} `json:"group"`
	}

	keptJSONErr := errors.Join(json.Unmarshal(keptData, &kept), json.Unmarshal(keptState, &keptSaved))

	err = root.WriteFile(accountPath, []byte(deletableAccount), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	second := new(exec.Cmd)
	second.Path = binary
	second.Args = []string{binary, setupVerb}

	second.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	second.Stdin = strings.NewReader("")

	secondOutput, secondErr := second.CombinedOutput()
	finalState, finalStateErr := root.ReadFile(statePath)
	finalData, finalDataErr := root.ReadFile(accountPath)

	var final accountDoc

	var finalSaved struct {
		Group struct {
			ChannelID int64 `json:"channelId"`
		} `json:"group"`
	}

	finalJSONErr := errors.Join(
		json.Unmarshal(finalData, &final), json.Unmarshal(finalState, &finalSaved),
	)

	wantChats := []docChat{{Kind: botChatKind, ID: 0, UserName: "tgc_aaaaaa_bot"}}

	got := []any{
		firstErr, keptStateErr, keptDataErr, keptJSONErr, secondErr, finalStateErr, finalDataErr,
		finalJSONErr,
		strings.Contains(string(firstOutput), completeLine),
		strings.Contains(string(firstOutput), "the setup group of tgc") &&
			strings.Contains(string(firstOutput), "next tgc setup deletes it"),
		keptSaved.Group.ChannelID, len(kept.Groups),
		strings.Contains(string(secondOutput), completeLine),
		finalSaved.Group.ChannelID, len(final.Groups),
		reflect.DeepEqual(final.Communities[0].Chats, wantChats),
	}

	want := []any{
		nil, nil, nil, nil, nil, nil, nil, nil, true, true, int64(1000), 1, true, int64(0), 0, true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nfirst:\n%s\nsecond:\n%s", got, want, firstOutput, secondOutput)
	}
}
