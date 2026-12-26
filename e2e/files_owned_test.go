//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	filesThread  = 501
	photoMessage = 31
	megabyteSize = 1 << 20
)

func TestPhotoWithCaptionReachesAnOwnedSessionAndRefusedFilesReachNothing(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(buildErr, homeErr, absErr, os.Rename(binDir+"/fakeclaude", binDir+"/claude"))
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Cleanup(func() { _ = os.RemoveAll(project) })

	root, rootErr := os.OpenRoot(home)

	err = errors.Join(
		rootErr, os.Mkdir(project, 0o750),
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

	env := slices.Concat(os.Environ(), []string{
		"HOME=" + home, appEnvID, appEnvHash, "PATH=" + binDir + ":" + os.Getenv("PATH"),
		"FAKECLAUDE_LOG=" + filepath.Join(home, "claude.log"),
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

	bot := newFakeBotAPI()

	defer bot.Close()

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}
	tgc.Env = slices.Concat(env, []string{"TGC_STANDIN_BOT_API=" + bot.URL()})

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	group := bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true }).Chat()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	bot.ServeFile("photo-big", []byte("png bytes"))
	bot.SayFile(group, filesThread, ownerID, photoMessage, "look at this", "photo", []any{
		map[string]any{keyFileID: "photo-small", keyFileSize: 5},
		map[string]any{keyFileID: "photo-big", keyFileSize: 9},
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == filesThread && strings.HasPrefix(call.Text(), "You said: look at this")
	})

	bot.SayFile(group, filesThread, ownerID, photoMessage+1, "", voiceWord, map[string]any{
		keyFileID: voiceFileID, keyFileSize: 9,
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+
			"Voice messages are not turned on. Run tgc voice on, on the computer."+noticeClose
	})

	bot.SayFile(group, filesThread, ownerID, photoMessage+2, "", "document", map[string]any{
		keyFileID: "big-1", "file_name": "dump.zip", keyFileSize: 21 * megabyteSize,
	})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Text() == noticeOpen+"The file dump.zip is larger than 20 MB, "+
			"the limit for files from Telegram. The message did not reach the session."+noticeClose
	})

	bot.ServeFile("album-1", []byte("first bytes"))
	bot.ServeFile("album-2", []byte("second bytes"))
	bot.SayAlbumPart(group, filesThread, ownerID, photoMessage+3, "album-7", "Both photos", "photo",
		[]any{map[string]any{keyFileID: "album-1", keyFileSize: 11}})
	bot.SayAlbumPart(group, filesThread, ownerID, photoMessage+4, "album-7", "", "photo",
		[]any{map[string]any{keyFileID: "album-2", keyFileSize: 12}})
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == filesThread && strings.HasPrefix(call.Text(), "You said: Both photos")
	})

	data, readErr := root.ReadFile("claude.log")

	var prompts []string

	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var entry claudeEntry

		lineErr := json.Unmarshal([]byte(line), &entry)
		readErr = errors.Join(readErr, lineErr)

		if entry.Event == "in" && entry.Type == "user" {
			prompts = append(prompts, entry.Text)
		}
	}

	topicFolder := strconv.Itoa(group) + "_" + strconv.Itoa(filesThread)
	saved := filepath.Join(project, ".tgc-files", topicFolder, "photo-31.jpg")

	tree, treeErr := os.OpenRoot(project)
	if treeErr != nil {
		t.Fatal(treeErr)
	}

	content, contentErr := tree.ReadFile(".tgc-files/" + topicFolder + "/photo-31.jpg")
	ignore, ignoreErr := tree.ReadFile(".tgc-files/.gitignore")

	wantPrompt := "look at this\n[File from Telegram: " + saved + "]"
	wantAlbum := "Both photos\n[File from Telegram: " +
		filepath.Join(project, ".tgc-files", topicFolder, "photo-34.jpg") + "]\n" +
		"[File from Telegram: " + filepath.Join(project, ".tgc-files", topicFolder, "photo-35.jpg") + "]"

	if errors.Join(readErr, contentErr, ignoreErr) != nil || len(prompts) != 2 ||
		prompts[0] != wantPrompt || prompts[1] != wantAlbum || string(content) != "png bytes" ||
		string(ignore) != "*\n" {
		t.Fatalf("prompts = %q, want %q; file %q (%v), ignore %q (%v), log error %v",
			prompts, wantPrompt, content, contentErr, ignore, ignoreErr, readErr)
	}
}

func TestClaudeSendsAPhotoAndADocumentThroughTheAddOnOfAnOwnedSession(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(buildErr, homeErr, absErr, os.Rename(binDir+"/fakeclaude", binDir+"/claude"))
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Cleanup(func() { _ = os.RemoveAll(project) })

	root, rootErr := os.OpenRoot(home)

	err = errors.Join(
		rootErr, os.Mkdir(project, 0o750),
		os.WriteFile(filepath.Join(project, "chart.png"), []byte("png bytes"), 0o600),
		os.WriteFile(filepath.Join(project, "notes.txt"), []byte("notes"), 0o600),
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

	env := slices.Concat(os.Environ(), []string{
		"HOME=" + home, appEnvID, appEnvHash, "PATH=" + binDir + ":" + os.Getenv("PATH"),
		"FAKECLAUDE_LOG=" + filepath.Join(home, "claude.log"),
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

	bot := newFakeBotAPI()

	defer bot.Close()

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}
	tgc.Env = slices.Concat(env, []string{"TGC_STANDIN_BOT_API=" + bot.URL()})

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	for range 500 {
		_, promptErr := root.Stat(promptSocketPath)
		if promptErr == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: https://t.me/c/")
	})

	data, readErr := root.ReadFile("claude.log")

	started := regexp.MustCompile(`"--session-id","([^"]+)"`).FindSubmatch(data)
	if readErr != nil || started == nil {
		t.Fatal(readErr, "no start of the session in the log")
	}

	sessionID := string(started[1])
	mod := modSocket{path: filepath.Join(home, promptSocketPath)}

	first, firstErr := mod.sendFile(t.Context(),
		`{"session":"`+sessionID+`","path":"chart.png","caption":"Chart"}`)
	second, secondErr := mod.sendFile(t.Context(),
		`{"session":"`+sessionID+`","path":"`+filepath.Join(project, "notes.txt")+
			`","caption":"Notes"}`)
	third, thirdErr := mod.sendFile(t.Context(), `{"session":"nobody","path":"notes.txt"}`)

	if errors.Join(firstErr, secondErr, thirdErr) != nil {
		t.Fatal(firstErr, secondErr, thirdErr)
	}

	answers := []string{first, second, third}

	photo := bot.WaitCall(t, "sendPhoto", func(fakeCall) bool { return true })
	document := bot.WaitCall(t, "sendDocument", func(fakeCall) bool { return true })

	wantAnswers := []string{
		"Sent chart.png to the Telegram topic.",
		"Sent notes.txt to the Telegram topic.",
		"This session has no Telegram topic, so the file was not sent.",
	}

	if !slices.Equal(answers, wantAnswers) {
		t.Fatalf("answers = %q, want %q", answers, wantAnswers)
	}

	if photo.Thread() != filesThread || photo.Params["caption"] != "Chart" ||
		photo.Params["file_name"] != "chart.png" || photo.Params["file_bytes"] != "png bytes" ||
		document.Thread() != filesThread || document.Params["caption"] != "Notes" ||
		document.Params["file_name"] != "notes.txt" || len(bot.Calls("sendPhoto")) != 1 ||
		len(bot.Calls("sendDocument")) != 1 {
		t.Fatalf("photo = %+v, document = %+v", photo.Params, document.Params)
	}
}
