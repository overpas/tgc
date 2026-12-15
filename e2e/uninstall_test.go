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
	"time"
)

const (
	sessionStorePath   = ".tgc-standin/secrets/account-session"
	deleteQuestionText = "Also delete them in Telegram with all their messages? " +
		"Type delete to delete them, or press Return to keep them."
)

func TestUninstallKeepsTheTelegramPartsWhenTheOwnerPressesReturn(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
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
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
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
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ") &&
			strings.HasSuffix(call.Text(), "/501"+noticeClose)
	})

	group := bot.Calls("createForumTopic")[0].Chat()

	bot.Say(group, 501, ownerID, "hello")
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && call.Text() == textHello
	})

	uninstall := new(exec.Cmd)
	uninstall.Path = binDir + "/tgc"
	uninstall.Args = []string{uninstall.Path, uninstallVerb}
	uninstall.Env = env
	uninstall.Stdin = strings.NewReader("yes\n\n")

	uninstallOutput, uninstallErr := uninstall.CombinedOutput()

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == 501 && call.Text() == textPaused
	})

	data, docErr := root.ReadFile(accountPath)
	_, agentErr := root.Stat(agentPath)
	_, tokenErr := root.Stat(botStorePath)
	_, sessionErr := root.Stat(sessionStorePath)
	_, folderErr := root.Stat(tgcFolderPath)
	_, logErr := root.Stat(logFolderPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	printed := new(exec.Cmd)
	printed.Path = binDir + "/" + serviceName
	printed.Args = []string{printed.Path, inspectVerb, target}
	printed.Env = env

	printedOutput, printedErr := printed.CombinedOutput()
	exitCode := 0

	exit, isExit := errors.AsType[*exec.ExitError](printedErr)
	if isExit {
		exitCode = exit.ExitCode()
	}

	unloaded := exitCode == notLoadedExit && strings.Contains(string(printedOutput), notLoadedText)

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	statusOutput, statusErr := status.CombinedOutput()

	again := new(exec.Cmd)
	again.Path = binDir + "/tgc"
	again.Args = []string{again.Path, uninstallVerb}
	again.Env = env
	again.Stdin = strings.NewReader("yes\n\n")

	againOutput, againErr := again.CombinedOutput()

	_, folderAfterErr := root.Stat(tgcFolderPath)

	got := []any{
		uninstallErr, docErr, jsonErr, statusErr, againErr, unloaded, doc.SignedIn,
		len(doc.Bots), len(doc.Groups), len(doc.Communities),
		errors.Is(agentErr, os.ErrNotExist), errors.Is(tokenErr, os.ErrNotExist),
		errors.Is(sessionErr, os.ErrNotExist), errors.Is(folderErr, os.ErrNotExist),
		errors.Is(logErr, os.ErrNotExist),
		strings.Contains(string(uninstallOutput), "Type yes to continue:"),
		strings.Contains(string(uninstallOutput), "the start at login"),
		strings.Contains(string(uninstallOutput), deleteQuestionText),
		strings.Contains(string(uninstallOutput), "What stays: the tgc file itself, "+
			"and the bot, the Community and the groups in Telegram."),
		strings.Contains(string(statusOutput), "tgc is not set up"),
		strings.Contains(string(againOutput), "There is nothing to uninstall."),
		errors.Is(folderAfterErr, os.ErrNotExist),
	}

	want := []any{
		nil, nil, nil, nil, nil, true, false, 1, 1, 1, true, true, true, true, true, true, true, true,
		true, true, true, true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nuninstall:\n%s\nstatus:\n%s\nsecond uninstall:\n%s",
			got, want, uninstallOutput, statusOutput, againOutput)
	}
}

func TestUninstallWithDeleteRemovesTheChatsAndTheBotInTelegram(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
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
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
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
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ")
	})

	uninstall := new(exec.Cmd)
	uninstall.Path = binDir + "/tgc"
	uninstall.Args = []string{uninstall.Path, uninstallVerb}
	uninstall.Env = env
	uninstall.Stdin = strings.NewReader("yes\ndelete\n")

	uninstallOutput, uninstallErr := uninstall.CombinedOutput()

	data, docErr := root.ReadFile(accountPath)
	_, folderErr := root.Stat(tgcFolderPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	got := []any{
		uninstallErr, docErr, jsonErr, doc.SignedIn, len(doc.Bots), len(doc.Groups),
		len(doc.Communities), errors.Is(folderErr, os.ErrNotExist),
		strings.Contains(string(uninstallOutput), "- the bot @tgc_"),
		strings.Contains(string(uninstallOutput), `- the Community "Claude Code"`),
		strings.Contains(string(uninstallOutput), "- the setup group of tgc"),
		strings.Contains(string(uninstallOutput), "- the group of the project "),
		strings.Contains(string(uninstallOutput), "What stays: the tgc file itself.\n"),
	}

	want := []any{nil, nil, nil, false, 0, 0, 0, true, true, true, false, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nuninstall:\n%s", got, want, uninstallOutput)
	}
}

func TestUninstallWithDeleteTreatsAGroupThatTelegramNoLongerHasAsDeleted(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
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
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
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
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ")
	})

	before, beforeErr := root.ReadFile(accountPath)

	var seeded accountDoc

	err = errors.Join(beforeErr, json.Unmarshal(before, &seeded))
	if err != nil {
		t.Fatal(err)
	}

	var raw map[string]any

	err = json.Unmarshal(before, &raw)
	if err != nil {
		t.Fatal(err)
	}

	listed, _ := raw["groups"].([]any)
	raw["groups"] = []any{}

	edited, marshalErr := json.Marshal(raw)

	err = errors.Join(marshalErr, root.WriteFile(accountPath, edited, 0o600))
	if err != nil {
		t.Fatal(err)
	}

	uninstall := new(exec.Cmd)
	uninstall.Path = binDir + "/tgc"
	uninstall.Args = []string{uninstall.Path, uninstallVerb}
	uninstall.Env = env
	uninstall.Stdin = strings.NewReader("yes\ndelete\n")

	uninstallOutput, uninstallErr := uninstall.CombinedOutput()

	data, docErr := root.ReadFile(accountPath)
	_, folderErr := root.Stat(tgcFolderPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	got := []any{
		uninstallErr, docErr, jsonErr, doc.SignedIn, len(doc.Bots), len(doc.Groups),
		len(doc.Communities), errors.Is(folderErr, os.ErrNotExist),
		strings.Contains(string(uninstallOutput), "- the bot @tgc_"),
		strings.Contains(string(uninstallOutput), `- the Community "Claude Code"`),
		strings.Contains(string(uninstallOutput), "- the group of the project "),
		len(seeded.Groups), len(listed),
		strings.Contains(string(uninstallOutput), "What stays: the tgc file itself.\n"),
	}

	want := []any{nil, nil, nil, false, 0, 0, 0, true, true, true, true, 1, 1, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nuninstall:\n%s", got, want, uninstallOutput)
	}
}

func TestUninstallRemovesNothingWithoutTheWordYes(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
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
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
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
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	declined := new(exec.Cmd)
	declined.Path = binDir + "/tgc"
	declined.Args = []string{declined.Path, uninstallVerb}
	declined.Env = env
	declined.Stdin = strings.NewReader("no\n")

	declinedOutput, declinedErr := declined.CombinedOutput()

	empty := new(exec.Cmd)
	empty.Path = binDir + "/tgc"
	empty.Args = []string{empty.Path, uninstallVerb}
	empty.Env = env
	empty.Stdin = strings.NewReader("")

	emptyOutput, emptyErr := empty.CombinedOutput()

	data, docErr := root.ReadFile(accountPath)
	_, agentErr := root.Stat(agentPath)
	_, tokenErr := root.Stat(botStorePath)
	_, stateErr := root.Stat(statePath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	printed := new(exec.Cmd)
	printed.Path = binDir + "/" + serviceName
	printed.Args = []string{printed.Path, inspectVerb, target}
	printed.Env = env

	printOutput, printErr := printed.CombinedOutput()

	got := []any{
		declinedErr, emptyErr, docErr, jsonErr, agentErr, tokenErr, stateErr, printErr, doc.SignedIn,
		len(doc.Bots), strings.Contains(string(declinedOutput), "Nothing was removed."),
		strings.Contains(string(emptyOutput), "Nothing was removed."),
		strings.Contains(string(printOutput), runningText),
	}

	want := []any{nil, nil, nil, nil, nil, nil, nil, nil, true, 1, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nno:\n%s\nempty:\n%s", got, want, declinedOutput, emptyOutput)
	}
}

func TestUninstallStopsWhenTelegramRefusesADeletionAndContinuesAfterTheFix(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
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
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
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
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	bot.Say(mainChat, 0, ownerID, "/new")

	picker := bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, picker.Buttons()[0][0].Data)
	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), noticeOpen+"Session started: ")
	})

	data, readErr := root.ReadFile(accountPath)

	var document map[string]any

	err = errors.Join(readErr, json.Unmarshal(data, &document))
	if err != nil {
		t.Fatal(err)
	}

	groups, isList := document["groups"].([]any)
	if !isList || len(groups) != 1 {
		t.Fatalf("account = %s, want the group of the project only", data)
	}

	group, isGroup := groups[0].(map[string]any)
	if !isGroup {
		t.Fatalf("account = %s, want a group", data)
	}

	group["undeletable"] = true

	marked, markErr := json.Marshal(document)

	err = errors.Join(markErr, root.WriteFile(accountPath, marked, 0o600))
	if err != nil {
		t.Fatal(err)
	}

	refused := new(exec.Cmd)
	refused.Path = binDir + "/tgc"
	refused.Args = []string{refused.Path, uninstallVerb}
	refused.Env = env
	refused.Stdin = strings.NewReader("yes\ndelete\n")

	refusedOutput, refusedErr := refused.CombinedOutput()

	afterData, afterErr := root.ReadFile(accountPath)
	_, agentErr := root.Stat(agentPath)
	_, sessionErr := root.Stat(sessionStorePath)
	_, folderErr := root.Stat(tgcFolderPath)

	var after accountDoc

	jsonErr := json.Unmarshal(afterData, &after)

	printed := new(exec.Cmd)
	printed.Path = binDir + "/" + serviceName
	printed.Args = []string{printed.Path, inspectVerb, target}
	printed.Env = env

	printedOutput, printedErr := printed.CombinedOutput()
	exitCode := 0

	exit, isExit := errors.AsType[*exec.ExitError](printedErr)
	if isExit {
		exitCode = exit.ExitCode()
	}

	unloaded := exitCode == notLoadedExit && strings.Contains(string(printedOutput), notLoadedText)

	unmarked := strings.Replace(string(afterData), `"undeletable": true`, `"undeletable": false`, 1)
	unmarkErr := root.WriteFile(accountPath, []byte(unmarked), 0o600)

	again := new(exec.Cmd)
	again.Path = binDir + "/tgc"
	again.Args = []string{again.Path, uninstallVerb}
	again.Env = env
	again.Stdin = strings.NewReader("yes\ndelete\n")

	againOutput, againErr := again.CombinedOutput()

	finalData, finalErr := root.ReadFile(accountPath)
	_, finalFolderErr := root.Stat(tgcFolderPath)

	var final accountDoc

	finalJSONErr := json.Unmarshal(finalData, &final)

	got := []any{
		afterErr, jsonErr, agentErr, sessionErr, folderErr, unmarkErr, againErr, finalErr,
		finalJSONErr, refusedErr == nil, after.SignedIn, len(after.Bots), len(after.Groups),
		unloaded, strings.Contains(string(refusedOutput), "Deleted in Telegram: the bot @tgc_"),
		strings.Contains(string(refusedOutput), "Run tgc uninstall again, or press Return"),
		strings.Count(string(refusedOutput), "tgc uninstall again") == 1,
		strings.Contains(string(refusedOutput), "tgc is stopped."),
		strings.Contains(string(refusedOutput), "press Return at the delete question"),
		final.SignedIn, len(final.Groups), len(final.Communities),
		errors.Is(finalFolderErr, os.ErrNotExist),
	}

	want := []any{
		nil, nil, nil, nil, nil, nil, nil, nil, nil, false, true, 0, 1, true, true, true, true, true,
		true, false, 0, 0, true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nrefused:\n%s\nsecond:\n%s",
			got, want, refusedOutput, againOutput)
	}
}

func TestUninstallAfterSignOutListsTheTelegramPartsAsStayingAndAsksNothingAboutThem(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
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
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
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

	signout := new(exec.Cmd)
	signout.Path = binDir + "/tgc"
	signout.Args = []string{signout.Path, signoutVerb}
	signout.Env = env

	signoutOutput, signoutErr := signout.CombinedOutput()

	uninstall := new(exec.Cmd)
	uninstall.Path = binDir + "/tgc"
	uninstall.Args = []string{uninstall.Path, uninstallVerb}
	uninstall.Env = env
	uninstall.Stdin = strings.NewReader("yes\ndelete\n")

	uninstallOutput, uninstallErr := uninstall.CombinedOutput()

	_, folderErr := root.Stat(tgcFolderPath)

	got := []any{
		setupErr, signoutErr, uninstallErr, errors.Is(folderErr, os.ErrNotExist),
		strings.Contains(string(uninstallOutput), "Also delete them"),
		strings.Contains(string(uninstallOutput), "What stays: the tgc file itself, "+
			"and the bot, the Community and the groups in Telegram."),
	}

	want := []any{nil, nil, nil, true, false, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nsetup:\n%s\nsignout:\n%s\nuninstall:\n%s",
			got, want, setupOutput, signoutOutput, uninstallOutput)
	}
}
