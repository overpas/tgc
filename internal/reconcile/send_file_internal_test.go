package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
	"github.com/overpas/tgc/mod"
)

const (
	secondSessionID = "own-2"
	chartFile       = "chart.png"
	logFile         = "log.txt"
	sentChartText   = "Sent chart.png to the Telegram topic."
	methodDocument  = "sendDocument"
)

func TestSendFileRequestsGoToTheTopicOfTheSessionThatAsks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		file       string
		size       int64
		asFile     bool
		relative   bool
		session    string
		wantMethod string
		wantThread int64
		wantReply  string
	}{
		{
			name: "image as a photo", file: chartFile, size: 10, asFile: false, relative: false,
			session: filesSessionID, wantMethod: "sendPhoto", wantThread: deskThread,
			wantReply: sentChartText,
		},
		{
			name: "image of the other session", file: chartFile, size: 10, asFile: false,
			relative: false, session: secondSessionID, wantMethod: "sendPhoto",
			wantThread: deskThread + 1, wantReply: sentChartText,
		},
		{
			name: "image as a file on request", file: chartFile, size: 10, asFile: true,
			relative: false, session: filesSessionID, wantMethod: methodDocument,
			wantThread: deskThread, wantReply: sentChartText,
		},
		{
			name: "image over 10 MB", file: "big.png", size: 11 * megabyte, asFile: false,
			relative: false, session: filesSessionID, wantMethod: methodDocument,
			wantThread: deskThread, wantReply: "Sent big.png to the Telegram topic.",
		},
		{
			name: "text file", file: logFile, size: 10, asFile: false, relative: false,
			session: filesSessionID, wantMethod: methodDocument, wantThread: deskThread,
			wantReply: "Sent " + logFile + " to the Telegram topic.",
		},
		{
			name: "relative path", file: logFile, size: 10, asFile: false, relative: true,
			session: filesSessionID, wantMethod: methodDocument, wantThread: deskThread,
			wantReply: "Sent " + logFile + " to the Telegram topic.",
		},
		{
			name: "file over 50 MB", file: "huge.bin", size: 50*megabyte + 1, asFile: false,
			relative: false, session: filesSessionID, wantMethod: "",
			wantThread: 0,
			wantReply:  "The file huge.bin is larger than 50 MB, the limit for files that tgc sends.",
		},
		{
			name: "unknown session", file: logFile, size: 10, asFile: false, relative: false,
			session: "nobody", wantMethod: "", wantThread: 0,
			wantReply: "This session has no Telegram topic, so the file was not sent.",
		},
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
			sessions := []store.Session{
				{
					ID: filesSessionID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
					TopicName: filesTopicName, Status: store.StatusOpen, StartedAt: time.Now(),
					EndedAt: time.Time{}, ProcessID: 1, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
				{
					ID: secondSessionID, Folder: folder, ChatID: deskChat, ThreadID: deskThread + 1,
					TopicName: filesTopicName, Status: store.StatusOpen, StartedAt: time.Now(),
					EndedAt: time.Time{}, ProcessID: 2, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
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
						filesProject: {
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
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				DeskRelease:  nil,
				FileRequests: nil, OwnerMessages: nil,
				AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

			first := &fakeSession{
				mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			second := &fakeSession{
				mutex: sync.Mutex{}, id: secondSessionID, pid: 2, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}

			current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, first, true)
			current.adopt(topicKey{chatID: deskChat, threadID: deskThread + 1}, second, true)

			path := filepath.Join(folder, test.file)

			writeErr := os.WriteFile(path, nil, 0o600)
			truncateErr := os.Truncate(path, test.size)

			if writeErr != nil || truncateErr != nil {
				t.Fatal(writeErr, truncateErr)
			}

			requested := path
			if test.relative {
				requested = test.file
			}

			replies := make(chan string, 1)

			current.handleFileRequest(attached.FileRequest{
				SessionID: test.session, Path: requested, Caption: "the caption",
				AsFile: test.asFile, Reply: func(text string) { replies <- text },
			})

			var reply string

			select {
			case reply = <-replies:
			case <-time.After(waitForFinish):
				t.Fatal("the request got no answer")
			}

			if reply != test.wantReply {
				t.Fatalf("reply = %q, want %q", reply, test.wantReply)
			}

			if test.wantMethod == "" {
				if len(fake.all("sendPhoto"))+len(fake.all(methodDocument)) != 0 {
					t.Fatal("a file went out, want none")
				}

				return
			}

			call := fake.waitFor(t, test.wantMethod, func(telegramCall) bool { return true })

			if call.thread() != test.wantThread || call.params["caption"] != "the caption" ||
				call.params["file_name"] != test.file {
				t.Fatalf("call = %+v, want thread %d and the file %s", call, test.wantThread, test.file)
			}
		})
	}
}

func TestSendFileRequestsRefuseAMissingFileAndAFolder(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	session := &fakeSession{
		mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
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
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: []store.Session{{
				ID: filesSessionID, Folder: folder, ChatID: deskChat, ThreadID: deskThread,
				TopicName: filesTopicName, Status: store.StatusOpen, StartedAt: time.Now(),
				EndedAt: time.Time{}, ProcessID: 1, ProgressMessageID: 0, Prompted: true,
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
		FileRequests:  nil,
		OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
		SpeechEngine: nil,
	})

	current.openQueue()

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	replies := make(chan string, 2)

	current.handleFileRequest(attached.FileRequest{
		SessionID: filesSessionID, Path: "missing.txt", Caption: "",
		AsFile: false, Reply: func(text string) { replies <- text },
	})
	current.handleFileRequest(attached.FileRequest{
		SessionID: filesSessionID, Path: folder, Caption: "",
		AsFile: false, Reply: func(text string) { replies <- text },
	})

	missing, directory := <-replies, <-replies

	wantMissing := "The file " + filepath.Join(folder, "missing.txt") +
		" does not exist or cannot be read."

	if missing != wantMissing || directory != folder+" is a folder, not a file." {
		t.Fatalf("replies = %q and %q", missing, directory)
	}
}

func TestSendFileRequestsFindADeskSessionByItsConversationID(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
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
		Out:  io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
		FileRequests: nil, OwnerMessages: nil,
		AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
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

	current.handleListed(t.Context(), attached.Event{
		Questions: nil, Dialog: nil,
		SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		Kind:          attached.EventListed, Key: deskKey, SessionID: deskConversationID,
		Folder: deskFolder,
		Name:   deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: folder, InputKey: "",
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

	found := current.record(deskKey)

	writeErr := os.WriteFile(filepath.Join(folder, "out.txt"), []byte("x"), 0o600)
	replies := make(chan string, 1)

	current.handleFileRequest(attached.FileRequest{
		SessionID: deskConversationID, Path: "out.txt", Caption: "", AsFile: false,
		Reply: func(text string) { replies <- text },
	})

	var reply string

	select {
	case reply = <-replies:
	case <-time.After(waitForFinish):
		t.Fatal("the request got no answer")
	}

	call := fake.waitFor(t, methodDocument, func(telegramCall) bool { return true })

	if writeErr != nil || reply != "Sent out.txt to the Telegram topic." ||
		call.thread() != found.ThreadID {
		t.Fatalf("reply %q (%v), call %+v, want the topic %d", reply, writeErr, call, found.ThreadID)
	}
}

func TestAddOnWaitsLongerForTheSendAnswerThanTheUploadMayTake(t *testing.T) {
	t.Parallel()

	files, err := mod.Files("/tmp/p.sock")
	if err != nil {
		t.Fatal(err)
	}

	found := regexp.MustCompile(`const sendTimeoutMs = (\d+)`).
		FindSubmatch(mod.PluginFile(files, mod.ModulePath))
	if found == nil {
		t.Fatal("the add-on has no send timeout")
	}

	millis, parseErr := strconv.Atoi(string(found[1]))
	if parseErr != nil {
		t.Fatal(parseErr)
	}

	if time.Duration(millis)*time.Millisecond <= sendDeadline {
		t.Fatalf("send timeout %dms, want more than the upload deadline %v", millis, sendDeadline)
	}
}
