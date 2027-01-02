package reconcile

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	deskFolder  = "/work/app"
	deskKey     = "local_x"
	deskChat    = int64(-1000000000701)
	deskThread  = int64(501)
	ownerChatID = int64(7)
	botUserName = "tgc_x_bot"
	deskName    = "Desk work"
	toolBash    = "Bash"
	promptFirst = "first"
	stepMake    = "make"
	betterName  = "Better name"
	listCommand = "/list"
	promptFixIt = "fix it"

	methodSendMessage = "sendMessage"
	methodCreateTopic = "createForumTopic"
)

const closingWords = "the closing words"

func TestDeskSessionShowsAWholeTurnInItsOwnTopic(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	topics := fake.all(methodCreateTopic)
	posted := account.posted()

	want := deskPost{
		group: provision.Group{ChannelID: 701, AccessHash: 9}, threadID: deskThread, text: promptFixIt,
	}

	if len(topics) != 1 || topics[0].name() != deskName || len(posted) != 1 || posted[0] != want {
		t.Fatalf("topics = %+v, posts = %+v, want the topic and the prompt in it", topics, posted)
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: "go test"},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Working · 1 step")
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 900001, ChatID: deskChat, ThreadID: deskThread, Text: promptFixIt,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 3, ChatID: deskChat, ThreadID: deskThread, Text: "hello from the phone",
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && call.text() == noticeOpen+deskNotReachedText+noticeClose
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 4, ChatID: ownerChatID, ThreadID: 0, Text: listCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), "Desk work</a> · desk · Working")
	})

	answers := 0

	for _, call := range fake.all(methodSendMessage) {
		if call.text() == promptFixIt || strings.Contains(call.text(), deskPromptLabel) {
			t.Fatalf("the mirrored prompt came back as %q", call.text())
		}

		if call.thread() == deskThread && call.text() == noticeOpen+deskNotReachedText+noticeClose {
			answers++
		}
	}

	if answers != 1 {
		t.Fatalf("the desk answer was sent %d times, want once for the plain message", answers)
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "All **done**", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
		return strings.Contains(call.text(), "Done · 1 step")
	})

	answer := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "<b>done</b>")
	})

	if answer.params["parse_mode"] != "HTML" || answer.thread() != deskThread {
		t.Fatalf("answer = %+v, want a formatted message in the topic", answer.params)
	}
}

func TestDeskPromptPostsInPartsAndFallsBackToTheBot(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	long := strings.Repeat("word ", 1900)

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: long, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	var joined strings.Builder

	posted := account.posted()
	for _, post := range posted {
		joined.WriteString(post.text)
	}

	if len(posted) < 2 || joined.String() != long {
		t.Fatalf("posts = %d, joined %d runes, want the long prompt in order", len(posted), joined.Len())
	}

	account.failOnPost = len(posted) + 2

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "ok", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: long, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread &&
			strings.HasPrefix(call.text(), noticeOpen+deskPromptLabel+":")
	})

	if len(account.posted()) != len(posted)+1 {
		t.Fatalf("posts = %d, want one more post before the failure", len(account.posted()))
	}
}

func TestDeskPromptOfTheAppIsABotLineWithTheTextFoldedAndNoPostOfTheOwner(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: createPR, Detail: prCommand},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && strings.Contains(call.text(), createPR)
	})

	want := "⚙️ <i>Create PR</i>\n<blockquote expandable>" +
		"&lt;pr-command&gt;Open a PR.&lt;/pr-command&gt;</blockquote>"

	if sent.text() != want || sent.params["parse_mode"] != "HTML" || len(account.posted()) != 0 {
		t.Fatalf("sent %q with %v and %d posts of the owner, want %q as HTML and no post",
			sent.text(), sent.params["parse_mode"], len(account.posted()), want)
	}
}

func TestDeskWaitsAtTheDeskAndStopsAnOpenTurnAtTheNextPrompt(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventWaiting, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, "waits before the step")

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+"waits before the step"+noticeClose
	})

	for _, call := range append(fake.all(methodSendMessage), fake.all("editMessageText")...) {
		if strings.Contains(call.text(), waitsForYou) || strings.Contains(call.text(), " steps · ") {
			t.Fatalf("progress before the first step: %q", call.text())
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Working · 1 step")
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventWaiting, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
		return strings.Contains(call.text(), "Waits for you at the desk")
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "second", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
		return strings.Contains(call.text(), "Stopped · 1 step")
	})
}

func TestDeskRenamesTheTopicWhenTheNameChanges(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: betterName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	renamed := fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
		return call.thread() == deskThread
	})

	for current.record(deskKey).TopicName != betterName {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(5 * time.Second):
			t.Fatal("the loop was not told that the rename succeeded")
		}
	}

	found := current.record(deskKey)

	if renamed.name() != betterName || found == nil || found.TopicName != betterName {
		t.Fatalf("rename = %q, record = %+v, want the new name in both", renamed.name(), found)
	}
}

func TestDeskRenamesOnceWhileTheRenameWaits(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	for range 5 {
		current.handleDeskEvent(t.Context(), attached.Event{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
			Name: betterName, ProcessID: 4242, Text: "",
			Step:   attached.Step{Tool: toolBash, Detail: stepMake},
			Notice: attached.Notice{Line: "", Detail: ""},
		})
	}

	fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
		return call.thread() == deskThread
	})
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Working")
	})

	time.Sleep(300 * time.Millisecond)

	if renames := len(fake.all(editTopicMethod)); renames != 1 {
		t.Fatalf("rename calls = %d, want 1", renames)
	}
}

func TestDeskDoesNotRetryARefusedRenameWithTheSameName(t *testing.T) {
	t.Parallel()

	var renames atomic.Int32

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(refusingTelegram{
		fakeTelegram: fake, code: http.StatusBadRequest, description: "Bad Request: TOPIC_CLOSED",
		refuses: func(method string, _ map[string]any) bool {
			if method != editTopicMethod {
				return false
			}

			renames.Add(1)

			return true
		},
	})

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: betterName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	deadline := time.Now().Add(5 * time.Second)

	for renames.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the rename was not asked for")
		}

		time.Sleep(10 * time.Millisecond)
	}

	for range 3 {
		current.handleDeskEvent(t.Context(), attached.Event{
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
			Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
			Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
			Name: betterName, ProcessID: 4242, Text: "",
			Step:   attached.Step{Tool: toolBash, Detail: stepMake},
			Notice: attached.Notice{Line: "", Detail: ""},
		})
	}

	time.Sleep(300 * time.Millisecond)

	if got := renames.Load(); got != 1 {
		t.Fatalf("rename calls = %d, want 1", got)
	}
}

func TestDeskNamesTheTopicByThePromptWhenTheSessionHasNoName(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: "", ProcessID: 4242, Step: attached.Step{Tool: "", Detail: ""},
		Text:   "Please refactor the whole parser module and then explain it",
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	created := fake.all(methodCreateTopic)

	if len(created) != 1 || created[0].name() != "Please refactor the whole parser module" {
		t.Fatalf("topic calls = %+v, want the first 40 characters of the prompt", created)
	}
}

func TestListShowsADeskSessionWithItsState(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 3, ChatID: ownerChatID, ThreadID: 0, Text: listCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	working := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), "Desk work</a> · desk · Working")
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventWaiting, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 4, ChatID: ownerChatID, ThreadID: 0, Text: listCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), "Desk work</a> · desk · Waits for you")
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "done", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 5, ChatID: ownerChatID, ThreadID: 0, Text: listCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), "Desk work</a> · desk · Ready")
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventEnd, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 6, ChatID: ownerChatID, ThreadID: 0, Text: listCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == 0 && strings.Contains(call.text(), "Desk work</a> · desk · Ended")
	})

	if working.text() == "" {
		t.Fatal("the first list was empty")
	}
}

func TestDeskCommandsInADeskTopicGetTheDeskAnswer(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	for index, text := range []string{"/stop", "/mode", "/model", "/close", greeting} {
		current.handleMessage(t.Context(), bot.Message{
			ID: int64(10 + index), ChatID: deskChat, ThreadID: deskThread, Text: text,
			Caption: "", AlbumID: "", Attachments: nil,
			TopicMessage: false, TopicName: "",
		})
	}

	deadline := time.Now().Add(15 * time.Second)

	for time.Now().Before(deadline) {
		answers := 0

		for _, call := range fake.all(methodSendMessage) {
			if call.text() == noticeOpen+deskNotReachedText+noticeClose ||
				call.text() == noticeOpen+deskCommandText+noticeClose {
				answers++
			}
		}

		if answers == 5 {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	found := current.record(deskKey)

	if found == nil || found.Status != store.StatusOpen {
		t.Fatalf("record = %+v, want the desk session still open after /close", found)
	}

	commandAnswers := 0
	notReachedAnswers := 0

	for _, call := range fake.all(methodSendMessage) {
		if call.text() == noticeOpen+deskCommandText+noticeClose {
			commandAnswers++
		}

		if call.text() == noticeOpen+deskNotReachedText+noticeClose {
			notReachedAnswers++
		}
	}

	if commandAnswers != 4 || notReachedAnswers != 1 || len(fake.all("closeForumTopic")) != 0 {
		t.Fatalf(
			"command answers = %d, not-reached answers = %d, closes = %d, want 4, 1 and no close",
			commandAnswers, notReachedAnswers, len(fake.all("closeForumTopic")),
		)
	}
}

func TestDeskTimerClosesTheTopicOfAGoneProcess(t *testing.T) {
	t.Parallel()

	alive := true

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil,
		DeskAlive:    func(context.Context, int, string) bool { return alive },
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.sweepDesks(t.Context())

	stayed := len(fake.all("closeForumTopic"))

	alive = false

	current.sweepDesks(t.Context())

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.HasPrefix(call.text(), noticeOpen+deskEndNoticeText)
	})
	fake.waitFor(t, "closeForumTopic", func(call telegramCall) bool {
		return call.thread() == deskThread
	})

	if stayed != 0 || current.record(deskKey).Status != store.StatusEnded {
		t.Fatalf(
			"closes before = %d, record = %+v, want an open topic until the process is gone",
			stayed, current.record(deskKey),
		)
	}
}

func TestDeskTopicDeletedByHandIsForgottenAndTheNextPromptMakesANewTopic(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.dropTopic(topicKey{chatID: deskChat, threadID: deskThread})

	forgotten := current.record(deskKey) == nil && len(current.desks.sessions) == 0

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "again", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	if !forgotten || len(fake.all(methodCreateTopic)) != 2 || len(current.state.Sessions) != 1 ||
		current.state.Sessions[0].ThreadID != deskThread+1 {
		t.Fatalf(
			"forgotten = %v, topics = %d, sessions = %+v",
			forgotten, len(fake.all(methodCreateTopic)), current.state.Sessions,
		)
	}
}

func TestDeskPromptOfASessionOfTgcTakesOverItsTopic(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: "s1", Folder: deskFolder, ChatID: deskChat, ThreadID: 3, TopicName: oldTopicName,
				Status: store.StatusPaused, StartedAt: time.Time{}, EndedAt: time.Time{},
				ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: "s1", SessionID: "s1", Folder: deskFolder,
		Name: "", ProcessID: 4242, Text: "continue", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(15 * time.Second):
			t.Fatal("the probe of the topic never finished")
		}
	}

	found := current.record("s1")

	fake.waitFor(t, "reopenForumTopic", func(call telegramCall) bool {
		return call.thread() == 3
	})

	if found == nil || !found.Desk || found.Status != store.StatusOpen ||
		found.TopicName != "Old name" ||
		len(fake.all(methodCreateTopic)) != 0 || len(account.posted()) != 1 {
		t.Fatalf(
			"record = %+v, topics = %d, want the old topic as a desk topic",
			found, len(fake.all(methodCreateTopic)),
		)
	}
}

func TestStopOfTgcMarksTheRunningDeskTurnAndLeavesTheTopicOpen(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFirst, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Working · 1 step")
	})

	current.releaseDesks()
	current.sends.Close()

	fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
		return strings.Contains(call.text(), bot.NotFollowedText)
	})

	if len(fake.all("closeForumTopic")) != 0 {
		t.Fatal("the topic closed when tgc stopped")
	}
}

func TestRecoveryClosesGoneDeskSessionsAndNeverTouchesALiveOne(t *testing.T) {
	t.Parallel()

	child := exec.CommandContext(t.Context(), "sh", "-c", "sleep 60", "desk-key-live")

	err := child.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})

	livePID := child.Process.Pid

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{
				{
					ID: "desk-key-live", Folder: deskFolder, ChatID: deskChat, ThreadID: 11,
					TopicName: "Live", Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: livePID, ProgressMessageID: 55, Prompted: true,
					Desk:           true,
					ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
				{
					ID: "desk-key-gone", Folder: deskFolder, ChatID: deskChat, ThreadID: 12,
					TopicName: "Gone", Status: store.StatusOpen, StartedAt: time.Time{},
					EndedAt: time.Time{}, ProcessID: 2147483, ProgressMessageID: 66, Prompted: true,
					Desk:           true,
					ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
			},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		DeskAlive:    func(_ context.Context, pid int, _ string) bool { return pid == livePID },
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.recoverSessions(t.Context())
	current.recoverDesks(t.Context())
	current.sends.Close()

	fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
		return call.params["message_id"] == float64(55) && call.text() == bot.NotFollowedText
	})
	fake.waitFor(t, "closeForumTopic", func(call telegramCall) bool {
		return call.thread() == 12
	})

	for _, call := range fake.all(methodSendMessage) {
		if call.thread() == 11 || strings.Contains(call.text(), pausedText) {
			t.Fatalf("recovery wrote %q to the live desk topic", call.text())
		}
	}

	live := current.record("desk-key-live")
	gone := current.record("desk-key-gone")

	if live.Status != store.StatusOpen || live.ProgressMessageID != 0 ||
		gone.Status != store.StatusEnded ||
		syscall.Kill(livePID, 0) != nil {
		t.Fatalf("live = %+v, gone = %+v, process error = %v", live, gone, syscall.Kill(livePID, 0))
	}
}

func TestDeskPromptAfterAnEndedTopicWasDeletedMakesANewTopicForThePrompt(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(refusingTelegram{
		fakeTelegram: fake, code: http.StatusBadRequest,
		description: "Bad Request: message thread not found",
		refuses: func(method string, params map[string]any) bool {
			thread, _ := params["message_thread_id"].(float64)

			return method == methodSendMessage && int64(thread) == 12
		},
	})

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: 12, TopicName: deskName,
				Status: store.StatusEnded, StartedAt: time.Time{}, EndedAt: time.Now(),
				ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: true,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(15 * time.Second):
			t.Fatal("the probe of the topic never finished")
		}
	}

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Working · 1 step")
	})

	posted := account.posted()
	found := current.record(deskKey)

	if len(fake.all(methodCreateTopic)) != 1 || len(posted) != 1 || posted[0].text != promptFixIt ||
		posted[0].threadID != deskThread || found == nil || found.ThreadID != deskThread ||
		len(current.state.Sessions) != 1 {
		t.Fatalf("posts = %+v, record = %+v, want one new topic with the prompt and its turn",
			posted, found)
	}
}

func TestDeskNoteBeforeTheAnswerNeverEditsTheProgress(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Working · 1 step")
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventNote, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: closingWords,
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})
	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: closingWords,
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, "editMessageText", func(call telegramCall) bool {
		return strings.Contains(call.text(), "Done · 1 step")
	})

	for _, call := range fake.all("editMessageText") {
		if strings.Contains(call.text(), closingWords) {
			t.Fatalf("the progress shows the last text as a note: %q", call.text())
		}
	}
}

func TestDeskCompactionOutsideATurnShowsNothingAndOpensNoTurn(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: closingWords,
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), closingWords)
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventCompaction, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: "Compact", Detail: "conversation"},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	_, err := current.sends.Send(bot.Outgoing{
		ChatID: deskChat, ThreadID: deskThread, Text: queueDrained,
		Format: bot.FormatPlain, Urgent: true, Silent: true, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == queueDrained
	})

	shown := false

	for _, call := range append(fake.all(methodSendMessage), fake.all("editMessageText")...) {
		shown = shown || strings.Contains(call.text(), "Compact")
	}

	if shown || current.desks.sessions[deskKey].turn != nil {
		t.Fatalf("shown = %v, turn = %v, want no progress and no open turn after a compaction "+
			"outside a turn", shown, current.desks.sessions[deskKey].turn)
	}
}

func TestDeskCompactionDuringAListedBusyTurnShowsTheStep(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventAnswer, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: closingWords,
		Step:   attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), closingWords)
	})

	current.desks.sessions[deskKey].busy = true

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventCompaction, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "",
		Step:   attached.Step{Tool: "Compact", Detail: "conversation"},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Compact conversation")
	})
}

func TestDeskPromptAfterTheGroupWasDeletedMakesANewGroupForThePrompt(t *testing.T) {
	t.Parallel()

	goneChat := int64(-1000000000555)

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(refusingTelegram{
		fakeTelegram: fake, code: http.StatusBadRequest, description: "Bad Request: chat not found",
		refuses: func(_ string, params map[string]any) bool {
			chat, _ := params["chat_id"].(float64)

			return int64(chat) == goneChat
		},
	})

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				deskFolder: {
					Group:  store.Group{ChannelID: 555, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: deskKey, Folder: deskFolder, ChatID: goneChat, ThreadID: 12, TopicName: deskName,
				Status: store.StatusEnded, StartedAt: time.Time{}, EndedAt: time.Now(),
				ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: true,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventStep, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: toolBash, Detail: stepMake},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(15 * time.Second):
			t.Fatal("the probe of the topic never finished")
		}
	}

	fake.waitForSendOrEdit(t, func(call telegramCall) bool {
		return strings.Contains(call.text(), "Working · 1 step")
	})

	posted := account.posted()
	found := current.record(deskKey)

	if account.created != 1 || len(posted) != 1 || posted[0].text != promptFixIt ||
		posted[0].threadID != deskThread || found == nil || found.ChatID != deskChat ||
		len(current.state.Sessions) != 1 {
		t.Fatalf("groups = %d, posts = %+v, record = %+v, want a new group with the prompt",
			account.created, posted, found)
	}
}

func TestDeskPromptThatTheAccountPostedLateIsNotAnsweredAtTheDesk(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 1,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread &&
			strings.HasPrefix(call.text(), noticeOpen+deskPromptLabel+":")
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 77, ChatID: deskChat, ThreadID: deskThread, Text: promptFixIt,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 78, ChatID: deskChat, ThreadID: deskThread, Text: "hello from the phone",
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && call.text() == noticeOpen+deskNotReachedText+noticeClose
	})

	answers := 0

	for _, call := range fake.all(methodSendMessage) {
		if call.thread() == deskThread && call.text() == noticeOpen+deskNotReachedText+noticeClose {
			answers++
		}
	}

	if answers != 1 {
		t.Fatalf("the desk answer was sent %d times, want once for the plain message", answers)
	}
}

func TestDeskSessionClosesItsTopicAtTheEndAndReopensItAtTheNextPrompt(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: "",
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil,
		DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: promptFixIt, Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventEnd, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.HasPrefix(
			call.text(), noticeOpen+"The session ended at the desk. This topic will be deleted on ",
		)
	})
	fake.waitFor(t, "closeForumTopic", func(call telegramCall) bool {
		return call.thread() == deskThread
	})

	current.handleDeskEvent(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Busy:          false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
		Kind: attached.EventPrompt, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: deskName, ProcessID: 4242, Text: "one more", Step: attached.Step{Tool: "", Detail: ""},
		Notice: attached.Notice{Line: "", Detail: ""},
	})

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(15 * time.Second):
			t.Fatal("the probe of the topic never finished")
		}
	}

	fake.waitFor(t, "reopenForumTopic", func(call telegramCall) bool {
		return call.thread() == deskThread
	})

	if len(fake.all(methodCreateTopic)) != 1 || len(account.posted()) != 2 {
		t.Fatalf(
			"topics = %d, posts = %d, want the same topic and two posts",
			len(fake.all(methodCreateTopic)), len(account.posted()),
		)
	}
}
