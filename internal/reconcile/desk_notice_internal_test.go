package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const (
	typedPrompt = "fix the failing build now"
	createPR    = "Create PR"
	prCommand   = "<pr-command>Open a PR.</pr-command>"
)

func startNoticeLoop(t *testing.T) (*loop, *fakeTelegram, *fakeAccount) {
	t.Helper()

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
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: account,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			Version: 0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{Folders: 10, KeepDays: 14, KeepForever: false}, Home: "",
		Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil,
		DeskHandOver: nil,
		DeskAllow:    nil, DeskRefuse: nil, DeskRelease: nil,
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	return current, fake, account
}

func deskEventOf(
	kind attached.EventKind, placeholder, text string, notice attached.Notice,
) attached.Event {
	return attached.Event{
		Busy: false, PlaceholderName: placeholder, RequestID: "", WorkFolder: "", InputKey: "",
		Kind: kind, Key: deskKey, SessionID: "s1", Folder: deskFolder,
		Name: "", ProcessID: 4242, Text: text, Step: attached.Step{Tool: "", Detail: ""},
		Notice: notice,
	}
}

func finishDeskStart(t *testing.T, current *loop) {
	t.Helper()

	for len(current.desks.starts) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the topic was never made")
		}
	}
}

func TestDeskPromptOfTheAppAsTheFirstEventMakesATopicNamedByTheFolderAndFoldsTheText(t *testing.T) {
	t.Parallel()

	current, fake, account := startNoticeLoop(t)
	notice := attached.Notice{Line: createPR, Detail: prCommand}

	current.handleDeskEvent(t.Context(), deskEventOf(attached.EventPrompt, "", "", notice))
	finishDeskStart(t, current)

	sent := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && strings.HasPrefix(call.text(), createPR)
	})

	topics := fake.all(methodCreateTopic)
	if len(topics) != 1 || topics[0].name() != "app" {
		t.Fatalf("topics = %+v, want one topic named by the folder", topics)
	}

	want := "Create PR\n<blockquote expandable>&lt;pr-command&gt;Open a PR.&lt;/pr-command&gt;" +
		"</blockquote>"

	if sent.text() != want || len(account.posted()) != 0 {
		t.Fatalf("sent %q and %d posts of the owner, want %q and no post",
			sent.text(), len(account.posted()), want)
	}

	current.handleDeskEvent(t.Context(), deskEventOf(attached.EventPrompt, "", "", notice))
	current.handleDeskEvent(t.Context(), deskEventOf(attached.EventPrompt, "", typedPrompt,
		attached.Notice{Line: "", Detail: ""}))

	renamed := fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
		return call.name() == typedPrompt
	})

	if edits := fake.all(editTopicMethod); len(edits) != 1 || renamed.thread() != deskThread {
		t.Fatalf("edits = %+v, want one rename to the first words of the typed prompt", edits)
	}
}

func TestDeskPromptOfTheAppAsTheFirstEventNamesTheTopicByTheNameOfClaudeCode(t *testing.T) {
	t.Parallel()

	current, fake, _ := startNoticeLoop(t)
	notice := attached.Notice{Line: createPR, Detail: prCommand}

	current.handleDeskEvent(t.Context(), deskEventOf(attached.EventPrompt, "Made up name", "", notice))
	finishDeskStart(t, current)

	topics := fake.all(methodCreateTopic)
	if len(topics) != 1 || topics[0].name() != "Made up name" {
		t.Fatalf("topics = %+v, want one topic named by Claude Code", topics)
	}

	current.handleDeskEvent(t.Context(), deskEventOf(attached.EventPrompt, "Made up name", typedPrompt,
		attached.Notice{Line: "", Detail: ""}))

	fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
		return call.name() == typedPrompt
	})
}

func TestDeskPromptOfContextOnlyKeepsTheTurnSoThatTheTextAnswerShows(t *testing.T) {
	t.Parallel()

	current, fake, account := startNoticeLoop(t)

	current.handleDeskEvent(t.Context(), deskEventOf(attached.EventPrompt, "", "",
		attached.Notice{Line: "", Detail: ""}))
	finishDeskStart(t, current)

	current.handleDeskEvent(t.Context(), deskEventOf(attached.EventAnswer, "", "All **done**",
		attached.Notice{Line: "", Detail: ""}))

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.thread() == deskThread && strings.Contains(call.text(), "<b>done</b>")
	})

	if len(account.posted()) != 0 {
		t.Fatalf("posts = %d, want no post of the owner", len(account.posted()))
	}
}
