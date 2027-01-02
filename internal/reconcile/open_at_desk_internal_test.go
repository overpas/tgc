package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	deskCommand  = "/" + commandDesk
	openedID     = "open-at-desk-id"
	openedConvID = "open-at-desk-conversation"
)

type openedWindow struct {
	desktopApp     bool
	folder         string
	conversationID string
	stopped        int
}

type fakeOpener struct {
	mutex   sync.Mutex
	opened  []openedWindow
	session *fakeSession
	err     error
}

func (o *fakeOpener) open(_ context.Context, desktopApp bool, folder, conversationID string) error {
	stopped := 0
	if o.session != nil {
		stopped = o.session.stopped()
	}

	o.mutex.Lock()
	defer o.mutex.Unlock()

	o.opened = append(o.opened, openedWindow{
		desktopApp: desktopApp, folder: folder, conversationID: conversationID, stopped: stopped,
	})

	return o.err
}

func (o *fakeOpener) windows() []openedWindow {
	o.mutex.Lock()
	defer o.mutex.Unlock()

	return append([]openedWindow(nil), o.opened...)
}

func TestDeskCommandEndsTheProcessAndOpensTheConversationInItsFolder(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -1)

	tests := []struct {
		name     string
		status   store.SessionStatus
		live     bool
		desk     bool
		worktree bool
		id       string
		after    store.SessionStatus
	}{
		{"idle session of tgc", store.StatusOpen, true, false, false, openedID, store.StatusPaused},
		{"worktree folder", store.StatusOpen, true, false, true, openedID, store.StatusPaused},
		{"paused session", store.StatusPaused, false, false, false, openedID, store.StatusPaused},
		{"ended session of tgc", store.StatusEnded, false, false, false, openedID, store.StatusEnded},
		{"ended desk session", store.StatusEnded, false, true, false, openedConvID, store.StatusEnded},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			folder := t.TempDir()
			record := store.Session{
				ID: openedID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: test.status, StartedAt: ended, EndedAt: ended,
				ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: test.desk,
				ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}

			if test.desk {
				record.ID, record.Prompted, record.ConversationID = deskKey, false, openedConvID
			}

			if test.worktree {
				folder = t.TempDir()
				record.WorkFolder = folder
			}

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{record},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: true, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				AssistantFolder: "",
				SpeechEngine:    nil,
			})
			opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: nil}
			current.openWindow = opener.open

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			topic := topicKey{chatID: deskChat, threadID: deskThread}
			stops := 0

			if test.live {
				opener.session = &fakeSession{
					mutex: sync.Mutex{}, id: openedID, pid: 4400, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
				}
				current.adopt(topic, opener.session, true)

				stops = 1
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			(<-current.calls)()

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.thread() == deskThread &&
					call.text() == noticeOpen+openingAtDeskText+noticeClose
			})

			found := current.record(test.id)
			got := []any{
				opener.windows(), len(current.live), found.Status, found.ProcessID, found.Desk,
				len(fake.all(methodClose)),
			}
			want := []any{
				[]openedWindow{{
					desktopApp: true, folder: folder, conversationID: test.id, stopped: stops,
				}},
				0, test.after, 0, false, 0,
			}

			if !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v", got, want)
			}
		})
	}
}

func TestDeskCommandThatCannotOpenChangesNothing(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -1)

	tests := []struct {
		name     string
		status   store.SessionStatus
		live     bool
		desk     bool
		prompted bool
		convID   string
		gone     bool
		holder   bool
		recorded bool
		answer   string
	}{
		{
			"open at the desk", store.StatusOpen, false, true, true, openedConvID, false, false, false,
			noticeOpen + alreadyAtDeskText + noticeClose,
		},
		{
			"no prompt yet", store.StatusPaused, false, false, false, "", false, false, false,
			noticeOpen + noPromptText + noticeClose,
		},
		{
			"live with no prompt", store.StatusOpen, true, false, false, "", false, false, false,
			noticeOpen + noPromptText + noticeClose,
		},
		{
			"folder gone", store.StatusPaused, false, false, true, "", true, false, false,
			noticeOpen + cannotOpenText + ". The folder %s no longer exists." + noticeClose,
		},
		{
			"folder of a live session gone", store.StatusOpen, true, false, true, "", true, false, false,
			noticeOpen + cannotOpenText + ". The folder %s no longer exists." + noticeClose,
		},
		{
			"no conversation id", store.StatusEnded, false, true, false, "", false, false, false,
			noticeOpen + unknownConversationText + noticeClose,
		},
		{
			"another topic holds it", store.StatusEnded, false, true, false, openedConvID, false, true,
			false, noticeOpen + anotherTopicText + " https://t.me/c/77/88" + staysEndedText + noticeClose,
		},
		{
			"in the live-session records", store.StatusPaused, false, false, true, "", false, false, true,
			noticeOpen + alreadyAtDeskText + noticeClose,
		},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			sessionID := openedID + strconv.Itoa(index)
			home := t.TempDir()
			folder := t.TempDir()

			if test.gone {
				folder = filepath.Join(folder, "gone")
			}

			sessions := []store.Session{{
				ID: sessionID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: test.status, StartedAt: ended, EndedAt: ended,
				ProcessID: 0, ProgressMessageID: 0, Prompted: test.prompted, Desk: test.desk,
				ConversationID: test.convID, StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}}

			if test.holder {
				sessions = append(sessions, store.Session{
					ID: openedConvID, Folder: folder, ChatID: -1000000000077, ThreadID: 88,
					TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
					ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false, ConversationID: "",
					StartID: "", FreshConversation: false,
					WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				})
			}

			recordedID := "unrelated"
			if test.recorded {
				recordedID = sessionID
			}

			pid := strconv.Itoa(os.Getpid())

			err := os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o750)
			if err == nil {
				err = os.WriteFile(filepath.Join(home, ".claude", "sessions", pid+".json"),
					[]byte(`{"sessionId":"`+recordedID+`","pid":`+pid+`}`), 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: sessions,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: home, Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				AssistantFolder: "",
				SpeechEngine:    nil,
			})
			opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: nil}
			current.openWindow = opener.open

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			session := &fakeSession{
				mutex: sync.Mutex{}, id: sessionID, pid: 4401, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}

			t.Cleanup(session.Stop)

			if test.live {
				current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)
			}

			if test.desk && test.status == store.StatusOpen {
				current.desks.sessions[sessionID] = newDeskSession(*current.record(sessionID))
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			want := test.answer
			if test.gone {
				want = strings.Replace(want, "%s", folder, 1)
			}

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == want
			})

			found := current.record(sessionID)
			got := []any{
				len(current.openings.running), session.stopped(), len(current.live), found.Status,
				found.ID,
			}
			live := map[bool]int{true: 1}[test.live]

			if wanted := []any{0, 0, live, test.status, sessionID}; !reflect.DeepEqual(got, wanted) {
				t.Fatalf("results = %v, want %v", got, wanted)
			}
		})
	}
}

func TestDeskSessionThatShowsAfterTheOpeningTakesTheTopicOfTheEndedSession(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	ended := time.Now().AddDate(0, 0, -1)
	folder := t.TempDir()
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				endedProject: {
					Group: store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true}, Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: deskKey, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
				ProcessID: 0, ProgressMessageID: 0, Prompted: false, Desk: true,
				ConversationID: openedConvID, StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
		AssistantFolder: "",
		SpeechEngine:    nil,
	})
	opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: nil}
	current.openWindow = opener.open

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	(<-current.calls)()

	current.handleListed(t.Context(), attached.Event{
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Questions:     nil, Dialog: nil, Busy: false, PlaceholderName: "", RequestID: "",
		WorkFolder: "", InputKey: "", Kind: attached.EventListed, Key: openedConvID,
		SessionID: openedConvID, Folder: folder, Name: deskName, ProcessID: 4242, Text: "",
		Step: attached.Step{Tool: "", Detail: ""}, Notice: attached.Notice{Line: "", Detail: ""},
	})

	(<-current.calls)()

	found := current.record(openedConvID)
	current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, sentinelText)
	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+sentinelText+noticeClose
	})

	got := []any{
		len(fake.all("editForumTopic")), found.TopicName,
		len(current.state.Sessions), found.ThreadID, found.Status, found.Desk,
		current.desks.sessions[openedConvID] != nil,
		current.openings.holds(topicKey{chatID: deskChat, threadID: deskThread}),
	}

	want := []any{0, endedTopicName, 1, deskThread, store.StatusOpen, true, true, false}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: the same topic follows the desk session", got, want)
	}

	fake.waitFor(t, methodReopen, func(call telegramCall) bool { return call.thread() == deskThread })

	if created := fake.all(methodCreateTopic); len(created) != 0 {
		t.Fatalf("created topics = %v, want none", created)
	}
}

func TestTopicThatIsOpeningAtTheDeskStartsNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status store.SessionStatus
		text   string
		file   bool
	}{
		{"text to a paused session", store.StatusPaused, goOnText, false},
		{"text to an ended session", store.StatusEnded, goOnText, false},
		{"file to a paused session", store.StatusPaused, "", true},
		{"file to an ended session", store.StatusEnded, "", true},
		{"desk command to a paused session", store.StatusPaused, deskCommand, false},
		{"desk command to an ended session", store.StatusEnded, deskCommand, false},
		{"close of a paused session", store.StatusPaused, "/" + commandClose, false},
		{"close of an ended session", store.StatusEnded, "/" + commandClose, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			ended := time.Now().AddDate(0, 0, -1)
			folder := t.TempDir()
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: openedID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: test.status, StartedAt: ended, EndedAt: ended,
						ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				AssistantFolder: "",
				SpeechEngine:    nil,
			})
			opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: nil}
			current.openWindow = opener.open

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: nil, err: nil}
			current.startContinued = continuer.start

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			(<-current.calls)()

			var attachments []bot.Attachment
			if test.file {
				attachments = []bot.Attachment{{
					Kind: bot.AttachmentDocument, FileID: "f1", Name: "a.txt", MIME: "", Size: 1,
				}}
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: test.text,
				Caption: "", AlbumID: "", Attachments: attachments,
				TopicMessage: false, TopicName: "",
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+openingText+noticeClose
			})

			got := []any{
				len(continuer.started()), len(opener.windows()), len(fake.all("getFile")),
				current.record(openedID).Status,
			}
			if want := []any{0, 1, 0, test.status}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v", got, want)
			}
		})
	}
}

func TestFailedOpeningKeepsTheStateOfTheSessionAndGivesTheCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status store.SessionStatus
	}{
		{"paused session", store.StatusPaused},
		{"ended session", store.StatusEnded},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			ended := time.Now().AddDate(0, 0, -1)
			folder := t.TempDir()
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: openedID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: test.status, StartedAt: ended, EndedAt: ended,
						ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				AssistantFolder: "",
				SpeechEngine:    nil,
			})
			opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: errCannotContinue}
			current.openWindow = opener.open

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
				Caption: "", AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			})

			(<-current.calls)()

			want := noticeOpen + cannotOpenText + ": " + errCannotContinue.Error() +
				". To continue there: cd '" + folder + "' &amp;&amp; claude --resume " + openedID +
				". Or write here to continue it from Telegram." + noticeClose

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == want
			})

			found := current.record(openedID)

			got := []any{
				current.openings.holds(topicKey{chatID: deskChat, threadID: deskThread}), found.Status,
				found.EndedAt.Equal(ended),
			}
			if wanted := []any{false, test.status, true}; !reflect.DeepEqual(got, wanted) {
				t.Fatalf("results = %v, want %v", got, wanted)
			}
		})
	}
}

func TestMessageContinuesTheSessionThatDidNotShowAtTheDeskInTime(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	ended := time.Now().AddDate(0, 0, -1)
	folder := t.TempDir()
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				endedProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: openedID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusPaused, StartedAt: ended, EndedAt: ended,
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
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
		AssistantFolder: "",
		SpeechEngine:    nil,
	})
	opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: nil}
	current.openWindow = opener.open

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	started := &fakeSession{
		mutex: sync.Mutex{}, id: openedID, pid: 4402, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}
	continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: started, err: nil}
	current.startContinued = continuer.start
	current.openings.wait = time.Millisecond

	t.Cleanup(started.Stop)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	(<-current.calls)()

	time.Sleep(2 * time.Millisecond)

	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	got := []any{started.texts(), len(current.openings.topics)}
	if want := []any{[]string{goOnText}, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("texts of the session and openings = %v, want %v", got, want)
	}
}

func TestShutdownCancelsTheOpeningThatStillRuns(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	ended := time.Now().AddDate(0, 0, -1)
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				endedProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: openedID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusPaused, StartedAt: ended, EndedAt: ended,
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
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
		AssistantFolder: "",
		SpeechEngine:    nil,
	})
	cancelled := make(chan error, 1)
	current.openWindow = func(ctx context.Context, _ bool, _, _ string) error {
		<-ctx.Done()

		cancelled <- ctx.Err()

		return fmt.Errorf("open the window: %w", ctx.Err())
	}

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	current.sending.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		current.sending.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})

	done := make(chan struct{})

	go func() {
		current.shutdown(t.Context(), stop)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown() waits for an opening that nothing cancels")
	}

	err := <-cancelled
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("context of the opener = %v, want it cancelled", err)
	}
}

func TestDeskCommandDuringATurnOpensAfterTheAnswerAndTheWaitingMessages(t *testing.T) {
	t.Parallel()

	const (
		answer       = "first answer"
		secondAnswer = "second answer"
		waiting      = "and then this"
	)

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := filepath.Join(t.TempDir(), "project")

	err := os.Mkdir(folder, 0o750)
	if err != nil {
		t.Fatal(err)
	}

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				endedProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: openedID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
				EndedAt: time.Time{}, ProcessID: 4403, ProgressMessageID: 0, Prompted: false,
				Desk: false, ConversationID: "", StartID: "",
				FreshConversation: false, WorkFolder: "", OwnerNamed: false,
				StatusLine: store.StatusLine{
					MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
				},
			}},
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
		AssistantFolder: "",
		SpeechEngine:    nil,
	})
	session := &fakeSession{
		mutex: sync.Mutex{}, id: openedID, pid: 4403, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}
	opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: session, err: nil}
	current.openWindow = opener.open

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	current.sending.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		current.sending.Wait()
	})

	t.Cleanup(session.Stop)

	topic := topicKey{chatID: deskChat, threadID: deskThread}
	live := current.adopt(topic, session, true)

	for index, text := range []string{goOnText, deskCommand, deskCommand, waiting} {
		current.handleMessage(t.Context(), bot.Message{
			ID: int64(11 + index), ChatID: deskChat, ThreadID: deskThread, Text: text,
			Caption: "", AlbumID: "", Attachments: nil,
			TopicMessage: false, TopicName: "",
		})
	}

	current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
		Kind: owned.EventResult, Text: answer, Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
		Arguments: nil,
	}})

	afterFirst := []any{session.stopped(), len(current.openings.running)}

	current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
		Kind: owned.EventResult, Text: secondAnswer, Failed: false, Stopped: false,
		Request: owned.Request{ID: "", Tool: "", Summary: ""},
		Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
		Arguments: nil,
	}})

	current.openings.openers.Wait()

	current.sendNotice(topic, sentinelText)

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+sentinelText+noticeClose
	})

	var order []string

	for _, call := range fake.all(methodSendMessage) {
		switch call.text() {
		case answer, secondAnswer, noticeOpen + openingAtDeskText + noticeClose,
			noticeOpen + opensAtTurnEndText + noticeClose:
			order = append(order, call.text())
		}
	}

	got := []any{afterFirst, order, session.texts(), opener.windows()[0].stopped}
	want := []any{
		[]any{0, 0},
		[]string{
			noticeOpen + opensAtTurnEndText + noticeClose,
			noticeOpen + opensAtTurnEndText + noticeClose,
			answer, secondAnswer, noticeOpen + openingAtDeskText + noticeClose,
		},
		[]string{goOnText, waiting},
		1,
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %q, want %q", got, want)
	}
}

func TestDeskCommandThatWaitsForTheTurnEndsWithTheTurn(t *testing.T) {
	t.Parallel()

	const (
		byStop     = "stop the turn"
		byClose    = "close the session"
		byCrash    = "crash of the session"
		byShutdown = "tgc stops"
		byGone     = "folder gone at the end of the turn"
	)

	tests := []struct {
		name   string
		opened int
	}{
		{byStop, 1},
		{byClose, 0},
		{byCrash, 0},
		{byShutdown, 0},
		{byGone, 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			folder := filepath.Join(t.TempDir(), "project")

			err := os.Mkdir(folder, 0o750)
			if err != nil {
				t.Fatal(err)
			}

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: openedID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Time{},
						EndedAt: time.Time{}, ProcessID: 4403, ProgressMessageID: 0, Prompted: false,
						Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				AssistantFolder: "",
				SpeechEngine:    nil,
			})
			session := &fakeSession{
				mutex: sync.Mutex{}, id: openedID, pid: 4403, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: session, err: nil}
			current.openWindow = opener.open

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			current.sending.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				current.sending.Wait()
			})

			t.Cleanup(session.Stop)

			topic := topicKey{chatID: deskChat, threadID: deskThread}
			live := current.adopt(topic, session, true)

			for index, text := range []string{goOnText, deskCommand} {
				current.handleMessage(t.Context(), bot.Message{
					ID: int64(11 + index), ChatID: deskChat, ThreadID: deskThread, Text: text,
					Caption: "", AlbumID: "", Attachments: nil,
					TopicMessage: false, TopicName: "",
				})
			}

			switch test.name {
			case byStop, byClose:
				command := map[string]string{byStop: commandStop, byClose: commandClose}[test.name]

				current.handleMessage(t.Context(), bot.Message{
					ID: 20, ChatID: deskChat, ThreadID: deskThread, Text: "/" + command,
					Caption: "", AlbumID: "", Attachments: nil,
					TopicMessage: false, TopicName: "",
				})
			case byCrash:
				current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
					Kind: owned.EventEnded, Text: "", Failed: false, Stopped: false,
					Request: owned.Request{ID: "", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
					Arguments: nil,
				}})
			case byShutdown:
				current.shutdown(t.Context(), stop)
			case byGone:
				err = os.Remove(folder)
				if err != nil {
					t.Fatal(err)
				}
			}

			if test.name == byStop || test.name == byGone {
				current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
					Kind: owned.EventResult, Text: "", Failed: false, Stopped: test.name == byStop,
					Request: owned.Request{ID: "", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
					Arguments: nil,
				}})
			}

			current.openings.openers.Wait()

			if got := len(opener.windows()); got != test.opened {
				t.Fatalf("opened windows = %d, want %d", got, test.opened)
			}
		})
	}
}

func TestOnlyTheEndNoteAfterCloseOfASessionWithAConversationHasTheDeskButton(t *testing.T) {
	t.Parallel()

	const byOwner = "by the owner"

	tests := []struct {
		name     string
		status   store.SessionStatus
		prompted bool
		ending   string
		buttons  map[string]string
	}{
		{
			"close of a running session", store.StatusOpen, true, byOwner,
			map[string]string{openAtDeskButton: openAtDeskPrefix + "501"},
		},
		{
			"close of a paused session", store.StatusPaused, true, byOwner,
			map[string]string{openAtDeskButton: openAtDeskPrefix + "501"},
		},
		{"close with no prompt", store.StatusPaused, false, byOwner, map[string]string{}},
		{"the session stopped by itself", store.StatusOpen, true, "crash", map[string]string{}},
		{"the desk takes over with its key taken", store.StatusOpen, true, "taken", map[string]string{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{
						{
							ID: openedID, Folder: deskFolder, ChatID: deskChat, ThreadID: deskThread,
							TopicName: endedTopicName, Status: test.status, StartedAt: time.Time{},
							EndedAt: time.Time{}, ProcessID: 0, ProgressMessageID: 0, Prompted: test.prompted,
							Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
							WorkFolder: "", OwnerNamed: false,
							StatusLine: store.StatusLine{
								MessageID: 0, PinRequested: false, ShownText: "", Model: "",
								Effort: "", Mode: "", Branch: "",
							},
						},
						{
							ID: deskKey, Folder: deskFolder, ChatID: deskChat, ThreadID: 999,
							TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: time.Time{},
							EndedAt: time.Now(), ProcessID: 0, ProgressMessageID: 0, Prompted: true,
							Desk: true, ConversationID: "", StartID: "", FreshConversation: false,
							WorkFolder: "", OwnerNamed: false,
							StatusLine: store.StatusLine{
								MessageID: 0, PinRequested: false, ShownText: "", Model: "",
								Effort: "", Mode: "", Branch: "",
							},
						},
					},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				AssistantFolder: "",
				SpeechEngine:    nil,
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			session := &fakeSession{
				mutex: sync.Mutex{}, id: openedID, pid: 4404, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}

			t.Cleanup(session.Stop)

			topic := topicKey{chatID: deskChat, threadID: deskThread}

			var live *liveSession
			if test.status == store.StatusOpen {
				live = current.adopt(topic, session, true)
			}

			switch test.ending {
			case byOwner:
				current.handleMessage(t.Context(), bot.Message{
					ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "/" + commandClose,
					Caption: "", AlbumID: "", Attachments: nil,
					TopicMessage: false, TopicName: "",
				})
			case "crash":
				current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
					Kind: owned.EventEnded, Text: "", Failed: false, Stopped: false,
					Request: owned.Request{ID: "", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
					Arguments: nil,
				}})
			case "taken":
				current.handOverToDesk(live, attached.Event{
					SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
					Questions:     nil, Dialog: nil, Busy: false, PlaceholderName: "", RequestID: "",
					WorkFolder: "", InputKey: "", Kind: attached.EventListed, Key: deskKey,
					SessionID: openedID, Folder: deskFolder, Name: deskName, ProcessID: 4242, Text: "",
					Step: attached.Step{Tool: "", Detail: ""}, Notice: attached.Notice{Line: "", Detail: ""},
				})
			}

			note := fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), "This topic will be deleted on")
			})

			if got := note.buttons(); !reflect.DeepEqual(got, test.buttons) {
				t.Fatalf("buttons of %q = %v, want %v", note.text(), got, test.buttons)
			}
		})
	}
}

func TestTapOfTheDeskButtonOpensOnlyAnEndedSessionAndRemovesTheButtonAfterSuccess(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -1)

	tests := []struct {
		name    string
		status  store.SessionStatus
		data    string
		err     error
		answer  string
		opened  int
		removed int
	}{
		{"ended session", store.StatusEnded, openAtDeskPrefix + "501", nil, "", 1, 1},
		{"opening fails", store.StatusEnded, openAtDeskPrefix + "501", errCannotContinue, "", 1, 0},
		{"not ended", store.StatusPaused, openAtDeskPrefix + "501", nil, notEndedText, 0, 0},
		{"unknown topic", store.StatusEnded, openAtDeskPrefix + "777", nil, unknownTopicText, 0, 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: openedID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: test.status, StartedAt: ended, EndedAt: ended,
						ProcessID: 0, ProgressMessageID: 0, Prompted: true, Desk: false,
						ConversationID: "", StartID: "", FreshConversation: false, WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				AssistantFolder: "",
				SpeechEngine:    nil,
			})
			opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: test.err}
			current.openWindow = opener.open

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			current.handleCallback(t.Context(), bot.Callback{
				ID: "tap", ChatID: deskChat, ThreadID: deskThread, MessageID: 55, Data: test.data,
			})

			if test.opened > 0 {
				(<-current.calls)()
			}

			current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, sentinelText)

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+sentinelText+noticeClose
			})

			answer, _ := fake.all("answerCallbackQuery")[0].params["text"].(string)
			got := []any{answer, len(opener.windows()), len(fake.all("editMessageReplyMarkup"))}

			if want := []any{test.answer, test.opened, test.removed}; !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %v, want %v", got, want)
			}
		})
	}
}

func TestTapOfTheOpenAtDeskButtonWhileTheTopicIsOpeningOpensNoSecondWindow(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -1)
	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{},
			Sessions: []store.Session{{
				ID: openedID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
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
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
		AssistantFolder: "",
		SpeechEngine:    nil,
	})
	opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: nil}
	current.openWindow = opener.open

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleCallback(t.Context(), bot.Callback{
		ID: "tap-1", ChatID: deskChat, ThreadID: deskThread, MessageID: 55,
		Data: openAtDeskPrefix + "501",
	})
	current.handleCallback(t.Context(), bot.Callback{
		ID: "tap-2", ChatID: deskChat, ThreadID: deskThread, MessageID: 56,
		Data: openAtDeskPrefix + "501",
	})
	(<-current.calls)()

	current.sendNotice(topicKey{chatID: deskChat, threadID: deskThread}, sentinelText)

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+sentinelText+noticeClose
	})

	answer, _ := fake.all("answerCallbackQuery")[1].params["text"].(string)
	removed := fake.all("editMessageReplyMarkup")
	got := []any{answer, len(opener.windows()), len(removed), removed[0].params["message_id"]}

	if want := []any{openingText, 1, 1, float64(55)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}

func TestTopicThatIsOpeningAtTheDeskIsNotDeleted(t *testing.T) {
	t.Parallel()

	ended := time.Now().AddDate(0, 0, -14)
	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{
				endedProject: {
					Group: store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true}, Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: openedID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: endedTopicName, Status: store.StatusEnded, StartedAt: ended, EndedAt: ended,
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
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
		AssistantFolder: "",
		SpeechEngine:    nil,
	})
	opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: nil, err: nil}
	current.openWindow = opener.open

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	(<-current.calls)()

	current.deleteDue()

	if len(current.deletions.inProgress) != 0 || current.record(openedID) == nil {
		t.Fatalf("deletions = %v, want none while the topic is opening", current.deletions.inProgress)
	}
}

func TestDeskCommandDuringATurnWaitsForTheFileThatIsStillOnItsWay(t *testing.T) {
	t.Parallel()

	const (
		arrives = "the file arrives"
		fails   = "the download fails"
		text    = "a text behind the file"
		voice   = "a voice message and a text behind the failed file"
		waiting = "and then this"
		broken  = "broken-1"
	)

	voiceBehind := bot.Message{
		ID: 14, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "", AlbumID: "",
		Attachments: []bot.Attachment{{
			Kind: bot.AttachmentVoice, FileID: "voice-1", Name: "", MIME: "", Size: 1,
		}},
		TopicMessage: false, TopicName: "",
	}
	textBehind := bot.Message{
		ID: 15, ChatID: deskChat, ThreadID: deskThread, Text: waiting,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	}

	tests := []struct {
		name    string
		fileID  string
		behind  []bot.Message
		answers int
		prompts []string
	}{
		{arrives, "file-1", nil, 1, []string{goOnText, fileLinePrefix}},
		{fails, broken, nil, 0, []string{goOnText}},
		{text, "file-1", []bot.Message{textBehind}, 2, []string{goOnText, fileLinePrefix, waiting}},
		{voice, broken, []bot.Message{voiceBehind, textBehind}, 1, []string{goOnText, waiting}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{
						endedProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: openedID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: endedTopicName, Status: store.StatusOpen, StartedAt: time.Now(),
						EndedAt: time.Time{}, ProcessID: 4403, ProgressMessageID: 0, Prompted: true,
						Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
						WorkFolder: "", OwnerNamed: false,
						StatusLine: store.StatusLine{
							MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "",
							Mode: "", Branch: "",
						},
					}},
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					OpensDesktopApp: false, ReadableTitles: false, VoiceAnswers: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				AssistantFolder: "",
				SpeechEngine:    nil,
			})
			session := &fakeSession{
				mutex: sync.Mutex{}, id: openedID, pid: 4403, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			opener := &fakeOpener{mutex: sync.Mutex{}, opened: nil, session: session, err: nil}
			current.openWindow = opener.open

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			current.sending.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				current.sending.Wait()
			})

			t.Cleanup(session.Stop)

			topic := topicKey{chatID: deskChat, threadID: deskThread}
			live := current.adopt(topic, session, true)
			messages := []bot.Message{
				{
					ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: goOnText,
					Caption: "", AlbumID: "", Attachments: nil,
					TopicMessage: false, TopicName: "",
				},
				{
					ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: deskCommand,
					Caption: "", AlbumID: "", Attachments: nil,
					TopicMessage: false, TopicName: "",
				},
				{
					ID: 13, ChatID: deskChat, ThreadID: deskThread, Text: "",
					Caption: "", AlbumID: "", Attachments: []bot.Attachment{{
						Kind: bot.AttachmentDocument, FileID: test.fileID, Name: attachmentName,
						MIME: "", Size: 1,
					}},
					TopicMessage: false, TopicName: "",
				},
			}

			for _, message := range append(messages, test.behind...) {
				current.handleMessage(t.Context(), message)
			}

			current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
				Kind: owned.EventResult, Text: "", Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""},
				Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
				Arguments: nil,
			}})

			early := []int{len(current.openings.running)}

			for len(current.files.topics) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the download never ended")
				}
			}

			for range test.answers {
				early = append(early, len(current.openings.running))

				current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: owned.Event{
					Kind: owned.EventResult, Text: "", Failed: false, Stopped: false,
					Request: owned.Request{ID: "", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
					Arguments: nil,
				}})
			}

			if len(current.openings.running) != 1 {
				t.Fatalf("running openings = %d, want 1", len(current.openings.running))
			}

			current.openings.openers.Wait()

			if test.fileID == broken {
				fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
					return call.text() == noticeOpen+"The file a.txt did not reach the session: "+
						"telegram answered 400: Bad Request: wrong file_id."+noticeClose
				})
			}

			prompts := session.texts()
			for index, prompt := range prompts {
				if strings.HasPrefix(prompt, fileLinePrefix) {
					prompts[index] = fileLinePrefix
				}
			}

			got := []any{early, prompts, len(opener.windows())}
			want := []any{make([]int, test.answers+1), test.prompts, 1}

			if !reflect.DeepEqual(got, want) {
				t.Fatalf("results = %q, want %q", got, want)
			}
		})
	}
}
