package reconcile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/speech"
	"github.com/overpas/tgc/internal/store"
)

const (
	spokenWords     = "Please add a unit test."
	heardNotice     = noticeOpen + "Heard: " + spokenWords + noticeClose
	shortAnswer     = "I added the test."
	voiceSessionID  = "voice-1"
	methodSendVoice = "sendVoice"
	voiceMIME       = "audio/ogg"
	laterText       = "and then this"
	pickHeader      = "Pick"
	pickText        = "Pick one"
)

var errBroken = errors.New("whisper-cli failed: exit status 1")

type fakeSpeech struct {
	off      bool
	words    string
	language string
	heard    error
	spoken   error
	listen   chan struct{}
	voice    chan struct{}
	folder   string

	mutex sync.Mutex
	texts []string
}

func (s *fakeSpeech) On() bool {
	return !s.off
}

func (s *fakeSpeech) Transcribe(
	ctx context.Context, fetch func(ctx context.Context, destination io.Writer) error,
) (speech.Transcript, error) {
	err := fetch(ctx, io.Discard)
	if err != nil {
		return speech.Transcript{Text: "", Language: ""}, err
	}

	if s.listen != nil {
		select {
		case <-s.listen:
		case <-ctx.Done():
			return speech.Transcript{Text: "", Language: ""}, fmt.Errorf("stop whisper-cli: %w", ctx.Err())
		}
	}

	return speech.Transcript{Text: s.words, Language: s.language}, s.heard
}

func (s *fakeSpeech) Synthesize(
	ctx context.Context, text, _ string,
) (speech.Recording, error) {
	if s.voice != nil {
		select {
		case <-s.voice:
		case <-ctx.Done():
			return speech.Recording{Path: "", Discard: nil}, fmt.Errorf("stop say: %w", ctx.Err())
		}
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.texts = append(s.texts, text)

	if s.spoken != nil {
		return speech.Recording{Path: "", Discard: nil}, s.spoken
	}

	path := filepath.Join(s.folder, "voice.ogg")

	err := os.WriteFile(path, []byte("sound"), 0o600)
	if err != nil {
		return speech.Recording{Path: "", Discard: nil}, fmt.Errorf("write the voice: %w", err)
	}

	return speech.Recording{Path: path, Discard: func() { _ = os.Remove(path) }}, nil
}

func (s *fakeSpeech) made() []string {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return slices.Clone(s.texts)
}

func TestAVoiceMessageReachesTheSessionOfItsTopicAsWords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		status   store.SessionStatus
		words    string
		caption  string
		want     string
		prompted bool
	}{
		{"a running session", store.StatusOpen, spokenWords, "", spokenWords, true},
		{"a paused session", store.StatusPaused, spokenWords, "", spokenWords, true},
		{"an ended session", store.StatusEnded, spokenWords, "", spokenWords, true},
		{"a caption goes first", store.StatusOpen, spokenWords, "look", "look\n" + spokenWords, true},
		{"the first prompt", store.StatusOpen, spokenWords, "look", "look\n" + spokenWords, false},
		{"words are no command", store.StatusOpen, "/close the file", "", "close the file", true},
		{
			"a caption with a slash goes last", store.StatusOpen, "go on", stopCommandText,
			"go on\n" + stopCommandText, true,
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

			session := &fakeSession{
				mutex: sync.Mutex{}, id: voiceSessionID, pid: 5, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			continuer := &fakeContinuer{mutex: sync.Mutex{}, calls: nil, session: session, err: nil}
			logged := new(bytes.Buffer)
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{},
					Sessions: []store.Session{{
						ID: voiceSessionID, Folder: t.TempDir(), ChatID: deskChat, ThreadID: deskThread,
						TopicName: filesTopicName, Status: test.status, StartedAt: time.Now(),
						EndedAt: time.Now(), ProcessID: 0, ProgressMessageID: 0, Prompted: true,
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
					ReadableTitles: false, VoiceAnswers: false, OpensDesktopApp: false,
				},
				Home: t.TempDir(), Out: logged, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				SpeechEngine: &fakeSpeech{
					off: false, words: test.words, language: "en", heard: nil, spoken: nil, listen: nil,
					voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
				},
				AssistantFolder: "",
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

			t.Cleanup(session.Stop)

			if test.status == store.StatusOpen {
				current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, test.prompted)
			}

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: test.caption,
				AlbumID: "", Attachments: []bot.Attachment{{
					Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
				}},
				TopicMessage: false, TopicName: "",
			})

			for len(session.texts()) < 1 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the words never reached the session")
				}
			}

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.HasPrefix(call.text(), noticeOpen+"Heard: ")
			})

			if !test.prompted {
				fake.waitFor(t, editTopicMethod, func(call telegramCall) bool {
					return call.name() == spokenWords
				})
			}

			if got := session.texts(); got[0] != test.want || logged.Len() != 0 {
				t.Fatalf("prompts = %q, log %q, want %q and no log", got, logged, test.want)
			}
		})
	}
}

func TestAVoiceMessageThatGivesNoPromptGetsItsAnswer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		speech    speechEngine
		size      int64
		fileID    string
		want      string
		downloads int
	}{
		{
			name: "no speech engine", speech: nil, size: 9, fileID: "v1",
			want: voiceOffText, downloads: 0,
		},
		{
			name: "voice messages off", speech: &fakeSpeech{
				off: true, words: "", language: "", heard: nil, spoken: nil, listen: nil, voice: nil,
				folder: "", mutex: sync.Mutex{}, texts: nil,
			}, size: 9, fileID: "v1", want: voiceOffText, downloads: 0,
		},
		{
			name: "too large", speech: &fakeSpeech{
				off: false, words: "", language: "", heard: nil, spoken: nil, listen: nil, voice: nil,
				folder: "", mutex: sync.Mutex{}, texts: nil,
			}, size: 21 * megabyte, fileID: "v1",
			want: "The file voice-11.oga is larger than 20 MB, the limit for files from Telegram. " +
				"The message did not reach the session.",
			downloads: 0,
		},
		{
			name: "no words", speech: &fakeSpeech{
				off: false, words: "", language: "", heard: speech.ErrNoWords, spoken: nil, listen: nil,
				voice: nil, folder: "", mutex: sync.Mutex{}, texts: nil,
			}, size: 9, fileID: "v1", want: noWordsText, downloads: 1,
		},
		{
			name: "only a slash", speech: &fakeSpeech{
				off: false, words: " / ", language: "en", heard: nil, spoken: nil, listen: nil,
				voice: nil, folder: "", mutex: sync.Mutex{}, texts: nil,
			}, size: 9, fileID: "v1", want: noWordsText, downloads: 1,
		},
		{
			name: "the speech program fails", speech: &fakeSpeech{
				off: false, words: "", language: "", heard: errBroken, spoken: nil, listen: nil,
				voice: nil, folder: "", mutex: sync.Mutex{}, texts: nil,
			}, size: 9, fileID: "v1",
			want:      "The voice message did not reach the session: whisper-cli failed: exit status 1.",
			downloads: 1,
		},
		{
			name: "the download fails", speech: &fakeSpeech{
				off: false, words: "", language: "", heard: nil, spoken: nil, listen: nil, voice: nil,
				folder: "", mutex: sync.Mutex{}, texts: nil,
			}, size: 9, fileID: "broken-1",
			want: "The voice message did not reach the session: " +
				"telegram answered 400: Bad Request: wrong file_id.",
			downloads: 1,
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

			session := &fakeSession{
				mutex: sync.Mutex{}, id: voiceSessionID, pid: 5, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					ReadableTitles: false, VoiceAnswers: false, OpensDesktopApp: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				SpeechEngine:    test.speech,
				AssistantFolder: "",
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			t.Cleanup(session.Stop)

			current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "",
				AlbumID: "", Attachments: []bot.Attachment{{
					Kind: bot.AttachmentVoice, FileID: test.fileID, Name: "", MIME: voiceMIME,
					Size: test.size,
				}},
				TopicMessage: false, TopicName: "",
			})

			for len(current.files.topics) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the voice message never ended")
				}
			}

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), strings.ReplaceAll(test.want, `"`, "&quot;"))
			})

			if len(session.texts()) != 0 || len(fake.all("getFile")) != test.downloads {
				t.Fatalf("prompts = %q, downloads = %d, want %d", session.texts(),
					len(fake.all("getFile")), test.downloads)
			}
		})
	}
}

func TestATextThatFollowsAVoiceMessageReachesTheSessionAfterIt(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	session := &fakeSession{
		mutex: sync.Mutex{}, id: voiceSessionID, pid: 5, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}
	engine := &fakeSpeech{
		off: false, words: spokenWords, language: "en", heard: nil, spoken: nil,
		listen: make(chan struct{}), voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			ReadableTitles: false, VoiceAnswers: false, OpensDesktopApp: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{}, SpeechEngine: engine,
		AssistantFolder: "",
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "",
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
		}},
		TopicMessage: false, TopicName: "",
	})
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: laterText,
		Caption: "", AlbumID: "", Attachments: nil,
		TopicMessage: false, TopicName: "",
	})
	close(engine.listen)

	for len(live.queue) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the messages never reached the session")
		}
	}

	if got := session.texts(); !slices.Equal(got, []string{spokenWords}) ||
		live.queue[0].prompt.text != laterText {
		t.Fatalf("prompts = %q, queued %+v, want the words first", got, live.queue)
	}
}

func TestAVoiceMessageAnswersAnOpenQuestion(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	session := &answeringSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: voiceSessionID, pid: 1, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
		},
		notes: sync.Mutex{}, revised: nil, given: nil,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			ReadableTitles: false, VoiceAnswers: false, OpensDesktopApp: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
		SpeechEngine: &fakeSpeech{
			off: false, words: spokenWords, language: "en", heard: nil, spoken: nil, listen: nil,
			voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
		},
		AssistantFolder: "",
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)
	asked := newPendingQuestion(
		live, live.key, liveTarget{requestAnswers: live.session}, "7", 7, "r1",
		[]owned.Question{{Header: pickHeader, Text: pickText, Multi: false, Options: nil}},
	)

	receipt, err := current.sends.Send(bot.Outgoing{
		ChatID: deskChat, ThreadID: deskThread, Text: pickText, Format: bot.FormatNotice,
		Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	asked.receipt = receipt
	current.questions["7"] = asked

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "",
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
		}},
		TopicMessage: false, TopicName: "",
	})

	for len(session.answers()) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the words never answered")
		}
	}

	if got := session.answers(); got[0] != spokenWords || len(session.texts()) != 0 {
		t.Fatalf("answers = %q, prompts = %q", got, session.texts())
	}
}

func TestOnlyTheAnswerOfASpokenPromptGetsAVoice(t *testing.T) {
	t.Parallel()

	longAnswer := strings.Repeat("This is one sentence of the answer. ", 60)

	tests := []struct {
		name    string
		spoken  bool
		setting bool
		result  owned.Event
		noVoice error
		notice  string
		caption string
		made    int
		sent    int
	}{
		{
			name: "a spoken prompt", spoken: true, setting: true,
			noVoice: nil, notice: "", caption: "", made: 1, sent: 1, result: owned.Event{
				Kind: owned.EventResult, Text: shortAnswer, Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
		},
		{
			name: "a long answer", spoken: true, setting: true,
			noVoice: nil, notice: "", caption: "The rest is in the text.", made: 1, sent: 1,
			result: owned.Event{
				Kind: owned.EventResult, Text: longAnswer, Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
		},
		{
			name: "a typed prompt", spoken: false, setting: true,
			noVoice: nil, notice: "", caption: "", made: 0, sent: 0, result: owned.Event{
				Kind: owned.EventResult, Text: shortAnswer, Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
		},
		{
			name: "the setting is off", spoken: true, setting: false,
			noVoice: nil, notice: "", caption: "", made: 0, sent: 0, result: owned.Event{
				Kind: owned.EventResult, Text: shortAnswer, Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
		},
		{
			name: "a stopped turn", spoken: true, setting: true,
			noVoice: nil, notice: "", caption: "", made: 0, sent: 0, result: owned.Event{
				Kind: owned.EventResult, Text: "", Failed: false, Stopped: true,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
		},
		{
			name: "a failed turn", spoken: true, setting: true,
			noVoice: nil, notice: "", caption: "", made: 0, sent: 0, result: owned.Event{
				Kind: owned.EventResult, Text: "broken", Failed: true, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
		},
		{
			name: "nothing to speak", spoken: true, setting: true,
			noVoice: nil, notice: "", caption: "", made: 0, sent: 0, result: owned.Event{
				Kind: owned.EventResult, Text: "```\ncode\n```", Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
		},
		{
			name: "no voice for the language", spoken: true, setting: true,
			noVoice: speech.NoVoiceError{Language: "German"}, caption: "", made: 1, sent: 0,
			notice: "The computer has no voice for German, so this answer is only text.",
			result: owned.Event{
				Kind: owned.EventResult, Text: shortAnswer, Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
		},
		{
			name: "the voice fails", spoken: true, setting: true,
			noVoice: errBroken, caption: "", made: 1, sent: 0,
			notice: "The voice answer failed: whisper-cli failed: exit status 1.",
			result: owned.Event{
				Kind: owned.EventResult, Text: shortAnswer, Failed: false, Stopped: false,
				Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
				Questions: nil, Arguments: nil,
			},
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

			session := &fakeSession{
				mutex: sync.Mutex{}, id: voiceSessionID, pid: 5, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			engine := &fakeSpeech{
				off: false, words: spokenWords, language: "de", heard: nil, spoken: test.noVoice,
				listen: nil, voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					ReadableTitles: false, VoiceAnswers: test.setting,
					OpensDesktopApp: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				SpeechEngine: engine, AssistantFolder: "",
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			t.Cleanup(session.Stop)

			live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)
			message := bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "typed", Caption: "",
				AlbumID: "", Attachments: nil,
				TopicMessage: false, TopicName: "",
			}

			if test.spoken {
				message.Text = ""
				message.Attachments = []bot.Attachment{{
					Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
				}}
			}

			current.handleMessage(t.Context(), message)

			for len(session.texts()) < 1 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the prompt never reached the session")
				}
			}

			current.handleSessionEvent(t.Context(), sessionEvent{live: live, event: test.result})
			current.mediaWork.Wait()

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return test.notice == "" || strings.Contains(call.text(), test.notice)
			})

			if test.sent > 0 {
				voice := fake.waitFor(t, methodSendVoice, func(telegramCall) bool { return true })

				caption, _ := voice.params["caption"].(string)
				if caption != test.caption || voice.params["file_field"] != "voice" {
					t.Fatalf("voice = %+v, want caption %q", voice.params, test.caption)
				}
			}

			if len(engine.made()) != test.made || len(fake.all(methodSendVoice)) != test.sent {
				t.Fatalf("voices made %q, sent %d, want %d and %d", engine.made(),
					len(fake.all(methodSendVoice)), test.made, test.sent)
			}
		})
	}
}

func TestTheTextAnswerGoesOutBeforeTheVoiceIsReadyAndAQueuedSpokenPromptGetsItsVoice(
	t *testing.T,
) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	session := &fakeSession{
		mutex: sync.Mutex{}, id: voiceSessionID, pid: 5, events: make(chan owned.Event),
		closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
	}
	engine := &fakeSpeech{
		off: false, words: spokenWords, language: "en", heard: nil, spoken: nil, listen: nil,
		voice: make(chan struct{}), folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			ReadableTitles: false, VoiceAnswers: true, OpensDesktopApp: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{}, SpeechEngine: engine,
		AssistantFolder: "",
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	current.prompt(live, 11, plainPrompt("typed"))
	current.handleMessage(t.Context(), bot.Message{
		ID: 12, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "",
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
		}},
		TopicMessage: false, TopicName: "",
	})

	for len(live.queue) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the words were never queued")
		}
	}

	current.handleSessionEvent(t.Context(), sessionEvent{
		live: live, event: owned.Event{
			Kind: owned.EventResult, Text: "typed answer", Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
			Questions: nil, Arguments: nil,
		},
	})
	current.handleSessionEvent(t.Context(), sessionEvent{
		live: live, event: owned.Event{
			Kind: owned.EventResult, Text: shortAnswer, Failed: false, Stopped: false,
			Request: owned.Request{ID: "", Tool: "", Summary: ""}, Step: owned.Step{Tool: "", Detail: ""},
			Questions: nil, Arguments: nil,
		},
	})

	fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
		return call.text() == shortAnswer
	})

	early := len(fake.all(methodSendVoice))

	close(engine.voice)
	current.mediaWork.Wait()
	fake.waitFor(t, methodSendVoice, func(telegramCall) bool { return true })

	if early != 0 || !slices.Equal(engine.made(), []string{shortAnswer}) {
		t.Fatalf("voices before the text %d, made %q", early, engine.made())
	}
}

func TestTheAnswerOfASpokenDeskPromptGetsAVoice(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
	account := &fakeAccount{
		mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
		posts: nil, failOnPost: 0,
	}
	engine := &fakeSpeech{
		off: false, words: spokenWords, language: "en", heard: nil, spoken: nil, listen: nil,
		voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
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
			ReadableTitles: false, VoiceAnswers: true, OpensDesktopApp: false,
		},
		Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
		DeskCommands: nil, DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{}, SpeechEngine: engine,
		AssistantFolder: "",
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
		Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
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
		ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: "", Caption: "",
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
		}},
		TopicMessage: false, TopicName: "",
	})

	for len(port.taken()) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the words never reached the add-on")
		}
	}

	for _, event := range []attached.Event{
		{
			Kind: attached.EventPrompt, Key: deskKey, Text: spokenWords, SessionID: deskConversationID,
			Folder: deskFolder, WorkFolder: "", Name: deskName, ProcessID: 4242,
			Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
			RequestID: "", InputKey: "", Notice: attached.Notice{Line: "", Detail: ""},
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		},
		{
			Kind: attached.EventAnswer, Key: deskKey, Text: shortAnswer, SessionID: deskConversationID,
			Folder: deskFolder, WorkFolder: "", Name: deskName, ProcessID: 4242,
			Step: attached.Step{Tool: "", Detail: ""}, Busy: false, PlaceholderName: "",
			RequestID: "", InputKey: "", Notice: attached.Notice{Line: "", Detail: ""},
			Questions: nil, Dialog: nil,
			SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
		},
	} {
		current.applyDeskEvent(t.Context(), current.desks.sessions[deskKey], event)
	}

	current.mediaWork.Wait()
	fake.waitFor(t, methodSendVoice, func(telegramCall) bool { return true })

	if got := port.taken(); got[0].text != spokenWords || len(account.posted()) != 0 {
		t.Fatalf("offers = %+v, posts = %+v", got, account.posted())
	}
}

func TestAVoiceAnswerThatCannotBeSpokenOrSentGetsALine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		language string
		refused  bool
		notice   string
		made     int
	}{
		{
			name: "telegram refuses the voice message", language: "en", refused: true,
			notice: "The voice answer failed: telegram answered 400: Bad Request: voice refused.",
			made:   1,
		},
		{
			name: "the language is unknown", language: "", refused: false,
			notice: "The voice answer failed: the speech program found no language.", made: 0,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeTelegram{
				server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
			}
			fake.server = httptest.NewServer(http.HandlerFunc(
				func(res http.ResponseWriter, req *http.Request) {
					if test.refused && strings.HasSuffix(req.URL.Path, "/"+methodSendVoice) {
						res.WriteHeader(http.StatusBadRequest)
						_, _ = io.WriteString(res,
							`{"ok":false,"error_code":400,"description":"Bad Request: voice refused"}`)

						return
					}

					fake.ServeHTTP(res, req)
				},
			))

			t.Cleanup(fake.server.Close)

			session := &fakeSession{
				mutex: sync.Mutex{}, id: voiceSessionID, pid: 5, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			engine := &fakeSpeech{
				off: false, words: spokenWords, language: test.language, heard: nil, spoken: nil,
				listen: nil, voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					ReadableTitles: false, VoiceAnswers: true, OpensDesktopApp: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				SpeechEngine:    engine,
				AssistantFolder: "",
			})

			current.openQueue()

			runCtx, stop := context.WithCancel(context.Background())

			var running sync.WaitGroup

			running.Go(func() { current.sends.Run(runCtx) })

			t.Cleanup(func() {
				stop()
				running.Wait()
			})

			t.Cleanup(session.Stop)

			live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "",
				AlbumID: "", Attachments: []bot.Attachment{{
					Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
				}},
				TopicMessage: false, TopicName: "",
			})

			for len(session.texts()) < 1 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the words never reached the session")
				}
			}

			current.handleSessionEvent(t.Context(), sessionEvent{
				live: live, event: owned.Event{
					Kind: owned.EventResult, Text: shortAnswer, Failed: false, Stopped: false,
					Request: owned.Request{ID: "", Tool: "", Summary: ""},
					Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
					Arguments: nil,
				},
			})
			current.mediaWork.Wait()

			fake.waitFor(t, methodSendMessage, func(call telegramCall) bool {
				return strings.Contains(call.text(), test.notice)
			})

			if len(engine.made()) != test.made {
				t.Fatalf("voices made %q, want %d", engine.made(), test.made)
			}
		})
	}
}

func TestAStopOfTgcDuringSpeechWorkSendsNoFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		listen chan struct{}
		voice  chan struct{}
		banned string
	}{
		{"while the words are read", make(chan struct{}), nil, "did not reach the session"},
		{"while the voice is made", nil, make(chan struct{}), "The voice answer failed"},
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
				mutex: sync.Mutex{}, id: voiceSessionID, pid: 5, events: make(chan owned.Event),
				closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
			}
			engine := &fakeSpeech{
				off: false, words: spokenWords, language: "en", heard: nil, spoken: nil,
				listen: test.listen, voice: test.voice, folder: t.TempDir(), mutex: sync.Mutex{},
				texts: nil,
			}
			current := newLoop(Options{
				DeskArchived: nil,
				DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
				Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
				SaveState: func(store.State) error { return nil },
				State: store.State{
					ArchivesSince: time.Time{},
					Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
					CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
					MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
				},
				Settings: store.Settings{
					Folders: 10, KeepDays: 14, KeepForever: false,
					ReadableTitles: false, VoiceAnswers: true, OpensDesktopApp: false,
				},
				Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
				DeskSessions: nil, DeskCommands: nil,
				DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				SpeechEngine:    engine,
				AssistantFolder: "",
			})

			current.openQueue()

			sendCtx, stopSending := context.WithCancel(context.Background())
			t.Cleanup(stopSending)

			current.sending.Go(func() { current.sends.Run(sendCtx) })

			live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)
			runCtx, stop := context.WithCancel(context.Background())

			current.handleMessage(runCtx, bot.Message{
				ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "",
				AlbumID: "", Attachments: []bot.Attachment{{
					Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
				}},
				TopicMessage: false, TopicName: "",
			})

			if test.voice != nil {
				for len(session.texts()) < 1 {
					select {
					case call := <-current.calls:
						call()
					case <-time.After(waitForFinish):
						t.Fatal("the words never reached the session")
					}
				}

				current.handleSessionEvent(runCtx, sessionEvent{
					live: live, event: owned.Event{
						Kind: owned.EventResult, Text: shortAnswer, Failed: false, Stopped: false,
						Request: owned.Request{ID: "", Tool: "", Summary: ""},
						Step:    owned.Step{Tool: "", Detail: ""}, Questions: nil,
						Arguments: nil,
					},
				})
			}

			stop()
			current.mediaWork.Wait()

			for len(current.calls) > 0 {
				(<-current.calls)()
			}

			current.shutdown(runCtx, stopSending)

			for _, call := range fake.all(methodSendMessage) {
				if strings.Contains(call.text(), test.banned) {
					t.Fatalf("message %q, want none about the stop", call.text())
				}
			}
		})
	}
}

func TestAVoiceMessageRevisesAWaitingPlan(t *testing.T) {
	t.Parallel()

	fake := &fakeTelegram{
		server: nil, mutex: sync.Mutex{}, calls: nil, nextMessage: 100, nextThread: 500,
	}
	fake.server = httptest.NewServer(fake)

	t.Cleanup(fake.server.Close)

	session := &answeringSession{
		fakeSession: &fakeSession{
			mutex: sync.Mutex{}, id: voiceSessionID, pid: 1, events: make(chan owned.Event),
			closed: sync.Once{}, sent: nil, stops: 0, order: nil, titleErr: nil, sendErr: nil, status: nil,
		},
		notes: sync.Mutex{}, revised: nil, given: nil,
	}
	current := newLoop(Options{
		DeskArchived: nil,
		DeskAnswer:   nil, DeskApprove: nil, DeskRevise: nil, DeskRelease: nil,
		Bot: bot.New(fake.server.URL, "123:tok", ownerChatID, nil), Account: nil,
		SaveState: func(store.State) error { return nil },
		State: store.State{
			ArchivesSince: time.Time{},
			Version:       0, OwnerID: ownerChatID, BotUserName: botUserName, CommunityChannelID: 9,
			CommunityAccessHash: 0, Group: store.Group{ChannelID: 0, AccessHash: 0, BotAdded: false},
			MainLinked: false, Projects: map[string]store.Project{}, Sessions: nil,
		},
		Settings: store.Settings{
			Folders: 10, KeepDays: 14, KeepForever: false,
			ReadableTitles: false, VoiceAnswers: false, OpensDesktopApp: false,
		},
		Home: t.TempDir(), Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways,
		DeskSessions: nil, DeskCommands: nil, DeskHandOver: nil, DeskAllow: nil, DeskRefuse: nil,
		FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
		SpeechEngine: &fakeSpeech{
			off: false, words: spokenWords, language: "en", heard: nil, spoken: nil, listen: nil,
			voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
		},
		AssistantFolder: "",
	})

	current.openQueue()

	runCtx, stop := context.WithCancel(context.Background())

	var running sync.WaitGroup

	running.Go(func() { current.sends.Run(runCtx) })

	t.Cleanup(func() {
		stop()
		running.Wait()
	})

	t.Cleanup(session.Stop)

	live := current.adopt(topicKey{chatID: deskChat, threadID: deskThread}, session, true)

	receipt, err := current.sends.Send(bot.Outgoing{
		ChatID: deskChat, ThreadID: deskThread, Text: "The plan", Format: bot.FormatNotice,
		Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	current.plans["7"] = &pendingPlan{
		owner: live, topic: live.key, target: liveTarget{requestAnswers: live.session},
		requestID: "r1", key: "7", receipt: receipt, number: 7, modeTimer: nil,
	}

	current.handleMessage(t.Context(), bot.Message{
		ID: 11, ChatID: deskChat, ThreadID: deskThread, Text: "", Caption: "",
		AlbumID: "", Attachments: []bot.Attachment{{
			Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
		}},
		TopicMessage: false, TopicName: "",
	})

	for len(session.answers()) < 1 {
		select {
		case call := <-current.calls:
			call()
		case <-time.After(waitForFinish):
			t.Fatal("the words never revised the plan")
		}
	}

	if got := session.answers(); got[0] != spokenWords || len(session.texts()) != 0 {
		t.Fatalf("answers = %q, prompts = %q", got, session.texts())
	}
}

func TestAVoiceMessageOrAFileAnswersAnOpenQuestionOfADeskSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		attachment bot.Attachment
		want       string
	}{
		{
			name: "a voice message",
			attachment: bot.Attachment{
				Kind: bot.AttachmentVoice, FileID: "v1", Name: "", MIME: voiceMIME, Size: 9,
			},
			want: spokenWords,
		},
		{
			name: "a file",
			attachment: bot.Attachment{
				Kind: bot.AttachmentDocument, FileID: "d1", Name: attachmentName, MIME: "", Size: 1,
			},
			want: fileLinePrefix,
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
			port := &fakeHandOver{mutex: sync.Mutex{}, offers: nil, dones: nil, answer: nil}
			account := &fakeAccount{
				mutex: sync.Mutex{}, created: 0, addFails: 0, added: 0, linked: 0, lastTitle: "",
				posts: nil, failOnPost: 0,
			}

			var answered []string

			current := newLoop(Options{
				DeskArchived: nil,
				DeskApprove:  nil, DeskRevise: nil, DeskRelease: nil,
				DeskAnswer: func(_ string, answers [][]string) error {
					answered = append(answered, strings.Join(answers[0], ""))

					return nil
				},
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
					ReadableTitles: false, VoiceAnswers: false, OpensDesktopApp: false,
				},
				Home: "", Out: io.Discard, DeskEvents: nil, DeskAlive: deskAlways, DeskSessions: nil,
				DeskCommands: nil, DeskHandOver: port.offer, DeskAllow: nil, DeskRefuse: nil,
				FileRequests: nil, OwnerMessages: nil, SettingsFiles: absentSettingsFiles{},
				SpeechEngine: &fakeSpeech{
					off: false, words: spokenWords, language: "en", heard: nil, spoken: nil, listen: nil,
					voice: nil, folder: t.TempDir(), mutex: sync.Mutex{}, texts: nil,
				},
				AssistantFolder: "",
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
				Folder: folder,
				Name:   deskName, ProcessID: 4242, Text: "", Step: attached.Step{Tool: "", Detail: ""},
				Busy: false, PlaceholderName: "", RequestID: "", WorkFolder: "", InputKey: "",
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
				SettingLabels: owned.SettingLabels{Model: "", Effort: "", Mode: ""},
				Questions: []owned.Question{{
					Header: pickHeader, Text: pickText, Multi: false, Options: nil,
				}},
				Dialog: nil, Busy: false, PlaceholderName: "", RequestID: questionRequest,
				WorkFolder: "", InputKey: "", Kind: attached.EventQuestion, Key: deskKey,
				SessionID: deskConversationID, Folder: folder, Name: deskName, ProcessID: 4242, Text: "",
				Step:   attached.Step{Tool: toolQuestion, Detail: ""},
				Notice: attached.Notice{Line: "", Detail: ""},
			})

			found := current.record(deskKey)

			current.handleMessage(t.Context(), bot.Message{
				ID: 11, ChatID: found.ChatID, ThreadID: found.ThreadID, Text: "", Caption: "",
				AlbumID: "", Attachments: []bot.Attachment{test.attachment},
				TopicMessage: false, TopicName: "",
			})

			for len(current.files.topics) > 0 {
				select {
				case call := <-current.calls:
					call()
				case <-time.After(waitForFinish):
					t.Fatal("the message never ended")
				}
			}

			if len(answered) != 1 || !strings.HasPrefix(answered[0], test.want) ||
				len(port.taken()) != 0 {
				t.Fatalf("answered = %q, offers = %+v", answered, port.taken())
			}
		})
	}
}
