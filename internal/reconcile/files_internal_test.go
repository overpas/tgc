package reconcile

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	filesProject       = "/work/files"
	filesSessionID     = "own-1"
	filesTopicName     = "Files topic"
	deskConversationID = "conversation-9"
	megabyte           = 1 << 20
)

func TestFilesGoOnlyToTheSessionOfTheirTopicAndTextWaitsBehindThem(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	firstFolder, secondFolder := t.TempDir(), t.TempDir()
	first := &fakeSession{
		mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}
	second := &fakeSession{
		mutex: sync.Mutex{}, id: "own-2", pid: 2, events: make(chan owned.Event),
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
			MainLinked: false, Projects: map[string]store.Project{
				filesProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{
				{
					ID: filesSessionID, Folder: firstFolder, ChatID: deskChat, ThreadID: deskThread,
					TopicName: filesTopicName, Status: store.StatusOpen, StartedAt: time.Now(),
					EndedAt: time.Time{}, ProcessID: 1, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
					StatusLine: store.StatusLine{
						MessageID: 0, PinRequested: false, ShownText: "", Model: "", Effort: "", Mode: "", Branch: "",
					},
				},
				{
					ID: "own-2", Folder: secondFolder, ChatID: deskChat, ThreadID: deskThread + 1,
					TopicName: "Two", Status: store.StatusOpen, StartedAt: time.Now(),
					EndedAt: time.Time{}, ProcessID: 2, ProgressMessageID: 0, Prompted: true,
					Desk: false, ConversationID: "", StartID: "",
					FreshConversation: false, WorkFolder: "", OwnerNamed: false,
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
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil,
		DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil, DeskRelease: nil,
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

	firstLive := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, first, true)
	current.adopt(topicKey{chatID: deskChat, threadID: deskThread + 1}, second, true)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "look at this",
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentPhoto, FileID: "p1", Name: "", MIME: "image/jpeg", Size: 10,
		}},
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: laterText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 13, ChatID: deskChat, ThreadID: deskThread + 1, Text: "", Caption: "",
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentDocument, FileID: "d1", Name: "../log.txt", MIME: "text/plain", Size: 10,
		}},
		TopicMessage: false, TopicName: "",
	})

	for len(first.texts()) < 1 || len(second.texts()) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatalf("prompts = %q and %q", first.texts(), second.texts())
		}
	}

	firstTopic := strconv.FormatInt(deskChat, 10) + "_" + strconv.FormatInt(deskThread, 10)
	secondTopic := strconv.FormatInt(deskChat, 10) + "_" + strconv.FormatInt(deskThread+1, 10)
	firstPath := filepath.Join(firstFolder, ".tgc-files", firstTopic, "photo-11.jpg")
	secondPath := filepath.Join(secondFolder, ".tgc-files", secondTopic, "log.txt")

	tree, treeErr := os.OpenRoot(firstFolder)
	if treeErr != nil {
		t.Fatal(treeErr)
	}

	defer func() { _ = tree.Close() }()

	content, readErr := tree.ReadFile(".tgc-files/" + firstTopic + "/photo-11.jpg")
	ignore, ignoreErr := tree.ReadFile(".tgc-files/.gitignore")

	if readErr != nil || ignoreErr != nil || string(content) != "file bytes" ||
		string(ignore) != "*\n" {
		t.Fatalf("saved file %q (%v), ignore file %q (%v)", content, readErr, ignore, ignoreErr)
	}

	if got := first.texts(); len(got) != 1 ||
		got[0] != "look at this\n[File from Telegram: "+firstPath+"]" {
		t.Fatalf("first prompts = %q", got)
	}

	if got := second.texts(); len(got) != 1 || got[0] != "[File from Telegram: "+secondPath+"]" {
		t.Fatalf("second prompts = %q", got)
	}

	if len(firstLive.queue) != 1 || firstLive.queue[0].prompt.text != laterText {
		t.Fatalf("queued text = %+v, want the text that came after the file", firstLive.queue)
	}
}

func TestMessagesThatDoNotReachTheSessionGetTheirAnswers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		text        string
		attachments []bot.Attachment
		want        string
	}{
		{
			name: "voice message", text: "",
			attachments: []bot.Attachment{{
				Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
			}},
			want: "Voice messages are not turned on. Run tgc voice on, on the computer.",
		},
		{
			name: "file over 20 MB", text: "",
			attachments: []bot.Attachment{{
				Kind: bot.AttachmentDocument, FileID: "big", Name: "dump.zip", MIME: "", Size: 21 * megabyte,
			}},
			want: "The file dump.zip is larger than 20 MB, the limit for files from Telegram. " +
				"The message did not reach the session.",
		},
		{name: "sticker", text: "", attachments: nil, want: "Only text and files reach the session."},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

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
					MainLinked: false, Projects: map[string]store.Project{
						filesProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: filesSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: filesTopicName, Status: store.StatusOpen, StartedAt: time.Now(),
						EndedAt: time.Time{}, ProcessID: 1, ProgressMessageID: 0, Prompted: true,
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
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease:  nil,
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

			current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: test.text, Caption: "caption",
				AlbumID: "", Attachments: test.attachments,
				TopicMessage: false, TopicName: "",
			})

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return call.text() == noticeOpen+test.want+noticeClose
			})

			if len(session.texts()) != 0 || len(fake.all("getFile")) != 0 {
				t.Fatalf("prompts = %q, downloads = %d, want none", session.texts(), len(fake.all("getFile")))
			}
		})
	}
}

func TestAnAlbumGoesAsOnePromptWithTheCaptionAndACaptionIsNeverACommand(t *testing.T) {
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
			MainLinked: false, Projects: map[string]store.Project{
				filesProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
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

	current.albumWait = 30 * time.Millisecond

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	for index, caption := range []string{"", "/close now"} {
		current.handleMessage(t.Context(), bot.Message{
			ID: int64(21 + index), ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: caption,
			AlbumID: "album-1", Attachments: []bot.Attachment{{
				Kind: bot.AttachmentPhoto, FileID: "p" + string(rune('1'+index)), Name: "",
				MIME: "image/jpeg", Size: 10,
			}},
			TopicMessage: false, TopicName: "",
		})
	}

	for len(session.texts()) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the album never reached the session")
		}
	}

	topicFolder := strconv.FormatInt(deskChat, 10) + "_" + strconv.FormatInt(deskThread, 10)
	base := filepath.Join(folder, ".tgc-files", topicFolder)
	want := "[File from Telegram: " + filepath.Join(base, "photo-21.jpg") + "]\n" +
		"[File from Telegram: " + filepath.Join(base, "photo-22.jpg") + "]\n/close now"

	if got := session.texts(); len(got) != 1 || got[0] != want || session.stopped() != 0 {
		t.Fatalf("prompts = %q, stops = %d, want %q and no stop", got, session.stopped(), want)
	}
}

func TestAFileThatCannotBeDownloadedGetsItsAnswerAndSendsNothing(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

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
			MainLinked: false, Projects: map[string]store.Project{
				filesProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: filesSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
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

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "see",
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentDocument, FileID: "broken-1", Name: attachmentName, MIME: "", Size: 1,
		}},
		TopicMessage: false, TopicName: "",
	})

	want := "The file a.txt did not reach the session: " +
		"telegram answered 400: Bad Request: wrong file_id."

	for len(current.files.topics) > 0 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the failed download never ended")
		}
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+want+noticeClose
	})

	if len(session.texts()) != 0 {
		t.Fatalf("prompts = %q, want none", session.texts())
	}
}

func TestTheFirstPromptNamesTheTopicFromTheCaptionOrTheFirstFileName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		caption string
		want    string
	}{
		{name: "caption", caption: "Fix the chart", want: "Fix the chart"},
		{name: "file name", caption: "", want: "report.pdf"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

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
					MainLinked: false, Projects: map[string]store.Project{
						filesProject: {
							Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
							Linked: true,
						},
					},
					Sessions: []store.Session{{
						ID: filesSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: "New session", Status: store.StatusOpen, StartedAt: time.Now(),
						EndedAt: time.Time{}, ProcessID: 1, ProgressMessageID: 0, Prompted: false,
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
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease:  nil,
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

			current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, false)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: test.caption,
				AlbumID: "", Attachments: []bot.Attachment{{
					Kind: bot.AttachmentDocument, FileID: "d1", Name: "report.pdf", MIME: "", Size: 1,
				}},
				TopicMessage: false, TopicName: "",
			})

			for len(session.texts()) < 1 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the file never reached the session")
				}
			}

			fake.waitFor(t, "editForumTopic", func(call telegramCall) bool {
				return call.name() == test.want
			})
		})
	}
}

func TestAFileInAnEndedOrPausedTopicStartsTheSessionAgainWithTheFile(t *testing.T) {
	t.Parallel()

	for _, status := range []store.SessionStatus{store.StatusEnded, store.StatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(fake)

			t.Cleanup(fake.server.Close)

			folder := t.TempDir()
			started := &fakeSession{
				mutex: sync.Mutex{}, id: "again-1", pid: 5, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: started, err: nil}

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
					Sessions: []store.Session{{
						ID: "again-1", Folder: folder, ChatID: deskChat, ThreadID: deskThread,
						TopicName: "Again", Status: status, StartedAt: time.Now(),
						EndedAt: time.Now().AddDate(0, 0, -1), ProcessID: 0, ProgressMessageID: 0,
						Prompted: true, Desk: false, ConversationID: "", StartID: "", FreshConversation: false,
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
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests:  nil,
				OwnerMessages: nil, AssistantFolder: "", SettingsFiles: absentSettingsFiles{},
				DeskRelease:  nil,
				SpeechEngine: nil,
			})

			current.startContinued = continuer.start

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			t.Cleanup(started.Stop)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "go on",
				AlbumID: "", Attachments: []bot.Attachment{{
					Kind: bot.AttachmentDocument, FileID: "d1", Name: "notes.md", MIME: "", Size: 1,
				}},
				TopicMessage: false, TopicName: "",
			})

			for len(started.texts()) < 1 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the file never reached the session")
				}
			}

			topicFolder := strconv.FormatInt(deskChat, 10) + "_" + strconv.FormatInt(deskThread, 10)
			want := "go on\n[File from Telegram: " +
				filepath.Join(folder, ".tgc-files", topicFolder, "notes.md") + "]"

			if got := started.texts(); got[0] != want || len(continuer.started()) != 1 {
				t.Fatalf("prompts = %q after %d starts, want %q", got, len(continuer.started()), want)
			}
		})
	}
}

func TestAFileInADeskTopicGoesThroughTheAddOnWithTheWaitingReaction(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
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
		DeskCommands: nil, DeskHandOver: port.offer,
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
	current.desks.sessions[deskKey].busy = true

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: "", Caption: checkCaption,
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentDocument, FileID: "d1", Name: attachmentName, MIME: "", Size: 1,
		}},
		TopicMessage: false, TopicName: "",
	})

	for len(port.taken()) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the file never reached the add-on")
		}
	}

	topicFolder := strconv.FormatInt(found.ChatID, 10) + "_" + strconv.FormatInt(found.ThreadID, 10)
	want := "check it\n[File from Telegram: " +
		filepath.Join(folder, ".tgc-files", topicFolder, attachmentName) + "]"

	if got := port.taken(); len(got) != 1 || got[0].key != deskKey || got[0].text != want {
		t.Fatalf("offers = %+v, want %q", got, want)
	}

	fake.waitFor(t, "setMessageReaction", func(call telegramCall) bool {
		return call.params["message_id"] == float64(11)
	})
}

func TestAFileThatTheAddOnRefusesIsNotKept(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	folder := t.TempDir()
	refusal := attached.RefusalError{Text: "The add-on does not answer."}
	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: refusal}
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
		DeskCommands: nil, DeskHandOver: port.offer,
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: "", Caption: checkCaption,
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentDocument, FileID: "d1", Name: attachmentName, MIME: "", Size: 1,
		}},
		TopicMessage: false, TopicName: "",
	})

	for len(port.taken()) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the file never reached the add-on")
		}
	}

	topicFolder := strconv.FormatInt(found.ChatID, 10) + "_" + strconv.FormatInt(found.ThreadID, 10)

	_, statErr := os.Stat(filepath.Join(folder, ".tgc-files", topicFolder, attachmentName))
	if !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("the refused file is still saved: %v", statErr)
	}

	if remembered := current.files.take(deskKey); len(remembered) != 0 {
		t.Fatalf("remembered folders = %q, want none", remembered)
	}

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return strings.Contains(call.text(), refusal.Text)
	})
}
