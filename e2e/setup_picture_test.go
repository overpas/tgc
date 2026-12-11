//go:build e2e

package e2e_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const tgcFolder = "Library/Application Support/tgc"

func TestSetupAgainPutsThePictureOnTheBotAndTheCommunity(t *testing.T) {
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

	firstOutput, err := first.CombinedOutput()
	if err != nil {
		t.Fatalf("first setup failed: %v\n%s", err, firstOutput)
	}

	image := []byte("\x89PNG\r\n\x1a\nthe picture of the owner")

	err = root.WriteFile(tgcFolder+"/picture.png", image, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	second := new(exec.Cmd)
	second.Path = binary
	second.Args = []string{binary, setupVerb}

	second.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	second.Stdin = strings.NewReader("")

	secondOutput, err := second.CombinedOutput()
	if err != nil {
		t.Fatalf("second setup failed: %v\n%s", err, secondOutput)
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

	sum := sha256.Sum256(image)
	want := hex.EncodeToString(sum[:])

	if !strings.Contains(string(firstOutput), "No picture for the bot and the Community. "+
		"Put picture.jpg or picture.png in ") ||
		strings.Contains(string(secondOutput), "scan this code") ||
		!strings.Contains(string(secondOutput), "The bot has the picture now.") ||
		!strings.Contains(string(secondOutput), "The Community has the picture now.") ||
		!strings.Contains(string(secondOutput), completeLine) ||
		len(doc.Bots) != 1 || doc.Bots[0].Picture != want ||
		len(doc.Communities) != 1 || doc.Communities[0].Picture != want {
		t.Fatalf("first setup:\n%s\nsecond setup:\n%s\naccount: %+v", firstOutput, secondOutput, doc)
	}
}

func TestSetupCompletesWhenTelegramRefusesTheCommunityPicture(t *testing.T) {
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

	account := `{"twoStep":true,"twoStepPhrase":"hunter2","ownerId":4242,"botToken":"` + botLogin +
		`","communityPictureRefused":true}`

	err = root.MkdirAll(".tgc-standin", 0o750)
	if err == nil {
		err = root.MkdirAll(tgcFolder, 0o750)
	}

	if err == nil {
		err = root.WriteFile(accountPath, []byte(account), 0o600)
	}

	if err == nil {
		err = root.WriteFile(tgcFolder+"/picture.png", []byte("\x89PNG\r\n\x1a\nimage"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binary
	setup.Args = []string{binary, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	setup.Stdin = strings.NewReader("hunter2\n")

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

	if strings.Count(string(output), "tgc could not put the picture on the Community: ") != 1 ||
		!strings.Contains(string(output), "The bot has the picture now.") ||
		!strings.Contains(string(output), completeLine) ||
		len(doc.Bots) != 1 || doc.Bots[0].Picture == "" ||
		len(doc.Communities) != 1 || doc.Communities[0].Picture != "" {
		t.Fatalf("setup with a refused Community picture:\n%s\naccount: %+v", output, doc)
	}
}
