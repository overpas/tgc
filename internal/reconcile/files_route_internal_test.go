package reconcile

import (
	"context"
	"io"
	"net/http/httptest"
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
	attachmentName = "a.txt"
	checkCaption   = "check it"
)

type answeringSession struct {
	*fakeSession

	notes   sync.Mutex
	revised []string
	given   [][][]string
}

func (s *answeringSession) RevisePlan(_, message string) error {
	s.notes.Lock()
	defer s.notes.Unlock()

	s.revised = append(s.revised, message)

	return nil
}

func (s *answeringSession) AnswerQuestion(_ string, answers [][]string) error {
	s.notes.Lock()
	defer s.notes.Unlock()

	s.given = append(s.given, answers)

	return nil
}

func (s *answeringSession) answers() []string {
	s.notes.Lock()
	defer s.notes.Unlock()

	answers := append([]string(nil), s.revised...)

	for _, given := range s.given {
		answers = append(answers, strings.Join(given[0], ""))
	}

	return answers
}

func TestAFileMessageAnswersAnOpenQuestionOrRevisesAnOpenPlan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		open func(current *loop, live *liveSession, receipt *bot.Receipt)
	}{
		{"answers a question", func(current *loop, live *liveSession, receipt *bot.Receipt) {
			asked := newPendingQuestion(
				live, live.key, liveTarget{requestAnswers: live.session}, "7", 7, "r1",
				[]owned.Question{{Header: pickHeader, Text: pickText, Multi: false, Options: nil}},
			)
			asked.receipt = receipt
			current.questions["7"] = asked
		}},
		{"revises a plan", func(current *loop, live *liveSession, receipt *bot.Receipt) {
			current.plans["7"] = &pendingPlan{
				owner: live, topic: live.key, target: liveTarget{requestAnswers: live.session},
				requestID: "r1", key: "7", receipt: receipt, number: 7, modeTimer: nil,
			}
		}},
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
			session := &answeringSession{
				fakeSession: &fakeSession{
					mutex: sync.Mutex{}, id: filesSessionID, pid: 1, events: make(chan owned.Event),
					closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
				},
				notes: sync.Mutex{}, revised: nil, given: nil,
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

			live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

			receipt, err := current.sends.Send(bot.Outgoing{
				ChatID: deskChat, ThreadID: deskThread, Text: pickText, Format: bot.FormatNotice,
				Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
			})
			if err != nil {
				t.Fatal(err)
			}

			test.open(current, live, receipt)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "this one",
				AlbumID: "", Attachments: []bot.Attachment{{
					Kind: bot.AttachmentDocument, FileID: "d1", Name: attachmentName, MIME: "", Size: 1,
				}},
				TopicMessage: false, TopicName: "",
			})

			for len(session.answers()) < 1 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the file never answered")
				}
			}

			topicFolder := strconv.FormatInt(deskChat, 10) + "_" + strconv.FormatInt(deskThread, 10)
			want := "this one\n[File from Telegram: " +
				filepath.Join(folder, ".tgc-files", topicFolder, attachmentName) + "]"

			if got := session.answers(); len(got) != 1 || got[0] != want || len(session.texts()) != 0 {
				t.Fatalf("answers = %q and prompts = %q, want only %q", got, session.texts(), want)
			}
		})
	}
}

func TestAFileInADeskTopicThatCannotTakeMessagesGetsTheNoticeAndSavesNothing(t *testing.T) {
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: "", Caption: checkCaption,
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentDocument, FileID: "d1", Name: attachmentName, MIME: "", Size: 1,
		}},
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+deskNotReachedText+noticeClose
	})

	if len(fake.all("getFile")) != 0 {
		t.Fatalf("downloads = %d, want none", len(fake.all("getFile")))
	}
}

func TestAFileInAnEndedDeskTopicWithoutAConversationSavesNothing(t *testing.T) {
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
				filesProject: {
					Group:  store.Group{ChannelID: 701, AccessHash: 9, BotAdded: true},
					Linked: true,
				},
			},
			Sessions: []store.Session{{
				ID: deskKey, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
				TopicName: filesTopicName, Status: store.StatusEnded, StartedAt: time.Now(),
				EndedAt: time.Now(), ProcessID: 0, ProgressMessageID: 0, Prompted: true,
				Desk: true, ConversationID: "", StartID: "",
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
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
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

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: checkCaption,
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentDocument, FileID: "d1", Name: attachmentName, MIME: "", Size: 1,
		}},
		TopicMessage: false, TopicName: "",
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == noticeOpen+noConversationText+noticeClose
	})

	if len(fake.all("getFile")) != 0 {
		t.Fatalf("downloads = %d, want none", len(fake.all("getFile")))
	}
}
