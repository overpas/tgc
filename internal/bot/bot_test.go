package bot_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
)

const greeting = "hello"

func TestCallRetriesAfterTransportError(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()

		calls++
		if calls == 1 {
			hijacker, _ := res.(http.Hijacker)

			connection, _, hijackErr := hijacker.Hijack()
			if hijackErr == nil {
				_ = connection.Close()
			}

			return
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":8}}`)
	}))
	defer server.Close()

	var notes []string

	note := func(message string) { notes = append(notes, message) }
	client := bot.New(server.URL, "123:tok", 7, note)

	err := client.Answer(t.Context(), "cb", "hi")

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || calls != 2 {
		t.Fatalf("Answer() = %v after %d calls", err, calls)
	}

	if len(notes) != 1 || !strings.Contains(notes[0], "Telegram cannot be reached") {
		t.Fatalf("notes = %v, want one line that says Telegram cannot be reached", notes)
	}
}

func TestCallRetriesAfterServerError(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()

		calls++
		if calls == 1 {
			res.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(res, `{"ok":false,"error_code":502,"description":"Bad Gateway"}`)

			return
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":6}}`)
	}))
	defer server.Close()

	client := bot.New(server.URL, "123:tok", 7, nil)

	err := client.Answer(t.Context(), "cb", "hi")

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || calls != 2 {
		t.Fatalf("Answer() = %v after %d calls", err, calls)
	}
}

func TestCallWaitsRetryAfterOnTooManyRequests(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()

		calls++
		if calls == 1 {
			res.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(res,
				`{"ok":false,"error_code":429,"description":"Too Many","parameters":{"retry_after":1}}`)

			return
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":9}}`)
	}))
	defer server.Close()

	client := bot.New(server.URL, "123:tok", 7, nil)
	start := time.Now()

	err := client.Answer(t.Context(), "cb", "hi")

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || calls != 2 {
		t.Fatalf("Answer() = %v after %d calls", err, calls)
	}

	if elapsed := time.Since(start); elapsed < time.Second {
		t.Fatalf("Answer() came back after %v, want the wait of retry_after", elapsed)
	}
}

func TestPollDropsUpdatesOfOtherUsers(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var offsets []float64

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		var body map[string]any

		_ = json.Unmarshal(data, &body)

		mutex.Lock()
		defer mutex.Unlock()

		offset, _ := body["offset"].(float64)
		offsets = append(offsets, offset)

		_, _ = io.WriteString(res, `{"ok":true,"result":[
{"update_id":10,"message":{"message_id":1,"from":{"id":99},"chat":{"id":99},"text":"/new"}},
{"update_id":11,"callback_query":{"id":"c1","from":{"id":99},"data":"x",
 "message":{"message_id":2,"chat":{"id":99}}}},
{"update_id":12,"message":{"message_id":3,"message_thread_id":5,"from":{"id":7},
 "chat":{"id":-1001},"text":"hello"}},
{"update_id":13,"callback_query":{"id":"c2","from":{"id":7},"data":"a:1",
 "message":{"message_id":4,"message_thread_id":5,"chat":{"id":-1001}}}}]}`)
	}))
	defer server.Close()

	client := bot.New(server.URL, "123:tok", 7, nil)

	updates, err := client.Poll(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.Poll(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	mutex.Lock()
	defer mutex.Unlock()

	if len(updates) != 2 || updates[0].Message == nil || updates[0].Message.Text != greeting ||
		updates[0].Message.ThreadID != 5 || updates[1].Callback == nil ||
		updates[1].Callback.Data != "a:1" || updates[1].Callback.ChatID != -1001 ||
		updates[1].Callback.ThreadID != 5 || updates[1].Callback.MessageID != 4 {
		t.Fatalf("updates = %+v", updates)
	}

	if len(offsets) != 2 || offsets[0] != 0 || offsets[1] != 14 {
		t.Fatalf("offsets = %v, want 0 then 14", offsets)
	}
}

func TestPollGivesARenameOfATopicByTheOwnerAsItsOwnKind(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		from string
		edit string
		want []bot.Update
	}{
		{"rename", "7", `{"name":"Billing"}`, []bot.Update{{
			PinLine: nil,
			Message: nil, Callback: nil,
			Rename:       &bot.TopicRename{ChatID: -1001, ThreadID: 5, Name: "Billing"},
			CreatedTopic: nil,
		}}},
		{"icon only", "7", `{"icon_custom_emoji_id":"x"}`, []bot.Update{}},
		{"another user", "99", `{"name":"Billing"}`, []bot.Update{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(res, `{"ok":true,"result":[{"update_id":10,"message":{`+
					`"message_id":1,"message_thread_id":5,"from":{"id":`+test.from+`},`+
					`"chat":{"id":-1001},"forum_topic_edited":`+test.edit+`}}]}`)
			}))
			defer server.Close()

			client := bot.New(server.URL, "123:tok", 7, nil)

			updates, err := client.Poll(t.Context())

			if err != nil || !reflect.DeepEqual(updates, test.want) {
				t.Fatalf("updates = %+v, %v, want %+v", updates, err, test.want)
			}
		})
	}
}

func TestCallErrorHidesToken(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	address := server.URL
	server.Close()

	var notes []string

	client := bot.New(
		address, "123:secret-token", 7, func(message string) { notes = append(notes, message) },
	)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	_, err := client.Poll(ctx)

	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("Poll() error = %v, want an error with no token", err)
	}

	if len(notes) == 0 || strings.Contains(strings.Join(notes, "\n"), "secret-token") {
		t.Fatalf("notes = %v, want a note about the failed call with no token", notes)
	}
}

func TestCommandParsesName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		text string
		name string
		ok   bool
	}{
		{text: "/new", name: "new", ok: true},
		{text: "/close@tgc_bot now", name: "close", ok: true},
		{text: greeting, name: "", ok: false},
	}

	for _, test := range tests {
		t.Run(test.text, func(t *testing.T) {
			t.Parallel()

			name, ok := bot.Command(test.text)

			if name != test.name || ok != test.ok {
				t.Fatalf("Command(%q) = %q, %v", test.text, name, ok)
			}
		})
	}
}

func TestPollRetriesServerErrorsAndStopsOnRefusedToken(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()

		calls++

		switch calls {
		case 1:
			res.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(res, `{"ok":false,"error_code":502,"description":"Bad Gateway"}`)
		case 2:
			_, _ = io.WriteString(res, `{"ok":true,"result":[]}`)
		default:
			res.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(res, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
		}
	}))
	defer server.Close()

	var notes []string

	note := func(message string) { notes = append(notes, message) }
	client := bot.New(server.URL, "123:tok", 7, note)

	updates, firstErr := client.Poll(t.Context())
	_, secondErr := client.Poll(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	if firstErr != nil || len(updates) != 0 || calls != 3 {
		t.Fatalf("Poll() = %v, %v after %d calls, want a retry that succeeds", updates, firstErr, calls)
	}

	if len(notes) != 1 || !strings.Contains(notes[0], "Telegram cannot be reached") {
		t.Fatalf("notes = %v, want one line that says Telegram cannot be reached", notes)
	}

	if !errors.Is(secondErr, bot.ErrTokenRefused) {
		t.Fatalf("Poll() error = %v, want ErrTokenRefused", secondErr)
	}
}

func TestPollRetriesAnswersThatAreNotBotAPIJSON(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()

		calls++

		if calls == 1 {
			_, _ = io.WriteString(res, "<html><body>Sign in to the Wi-Fi</body></html>")

			return
		}

		_, _ = io.WriteString(res,
			`{"ok":true,"result":[{"update_id":1,"message":{"from":{"id":7},"chat":{"id":5},"text":"hi"}}]}`)
	}))
	defer server.Close()

	var notes []string

	note := func(message string) { notes = append(notes, message) }
	client := bot.New(server.URL, "123:tok", 7, note)

	updates, err := client.Poll(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || len(updates) != 1 || calls != 2 {
		t.Fatalf("Poll() = %v, %v after %d calls, want a retry that succeeds", updates, err, calls)
	}

	if len(notes) != 1 || !strings.Contains(notes[0], "Telegram cannot be reached") {
		t.Fatalf("notes = %v, want one line that says Telegram cannot be reached", notes)
	}
}

func TestPollReadsTheAttachmentsOfAMessage(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(res, `{"ok":true,"result":[
{"update_id":1,"message":{"message_id":1,"message_thread_id":5,"from":{"id":7},"chat":{"id":-1001},
 "caption":"look","photo":[{"file_id":"small","file_size":10},{"file_id":"big","file_size":900}]}},
{"update_id":2,"message":{"message_id":2,"from":{"id":7},"chat":{"id":-1001},
 "document":{"file_id":"doc","file_name":"log.txt","mime_type":"text/plain","file_size":42}}},
{"update_id":3,"message":{"message_id":3,"from":{"id":7},"chat":{"id":-1001},"media_group_id":"alb",
 "document":{"file_id":"part","file_name":"a.pdf","file_size":5}}},
{"update_id":4,"message":{"message_id":4,"from":{"id":7},"chat":{"id":-1001},
 "voice":{"file_id":"vo","mime_type":"audio/ogg","file_size":7}}},
{"update_id":5,"message":{"message_id":5,"from":{"id":7},"chat":{"id":-1001},
 "animation":{"file_id":"gif","file_name":"a.mp4","file_size":8},
 "document":{"file_id":"gif","file_name":"a.mp4","file_size":8}}},
{"update_id":6,"message":{"message_id":6,"from":{"id":7},"chat":{"id":-1001},
 "sticker":{"file_id":"st"}}}]}`)
	}))
	defer server.Close()

	client := bot.New(server.URL, "123:tok", 7, nil)

	updates, err := client.Poll(t.Context())
	if err != nil || len(updates) != 6 {
		t.Fatalf("Poll() = %d updates, %v", len(updates), err)
	}

	photo := updates[0].Message
	document := updates[1].Message
	part := updates[2].Message
	voice := updates[3].Message
	animation := updates[4].Message
	sticker := updates[5].Message

	if photo.Caption != "look" || len(photo.Attachments) != 1 ||
		photo.Attachments[0] != (bot.Attachment{
			Kind: bot.AttachmentPhoto, FileID: "big", Name: "", MIME: "image/jpeg", Size: 900,
		}) {
		t.Fatalf("photo message = %+v", photo)
	}

	if len(document.Attachments) != 1 || document.Attachments[0] != (bot.Attachment{
		Kind: bot.AttachmentDocument, FileID: "doc", Name: "log.txt", MIME: "text/plain", Size: 42,
	}) {
		t.Fatalf("document message = %+v", document)
	}

	if part.AlbumID != "alb" || len(part.Attachments) != 1 {
		t.Fatalf("album part = %+v", part)
	}

	if len(voice.Attachments) != 1 || voice.Attachments[0].Kind != bot.AttachmentVoice {
		t.Fatalf("voice message = %+v", voice)
	}

	if len(animation.Attachments) != 1 || animation.Attachments[0].Kind != bot.AttachmentAnimation {
		t.Fatalf("animation message = %+v, want one animation", animation)
	}

	if len(sticker.Attachments) != 0 || sticker.Text != "" || sticker.Caption != "" {
		t.Fatalf("sticker message = %+v, want no file and no text", sticker)
	}
}

func TestPollReadsTheTopicsOfTheOwner(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		message string
		want    []bot.Update
	}{
		{
			name: "the owner creates a topic",
			message: `"from":{"id":7},"message_thread_id":5,"is_topic_message":true,
"forum_topic_created":{"name":"Login bug","icon_color":1}`,
			want: []bot.Update{{
				PinLine: nil,
				Message: nil, Callback: nil, Rename: nil,
				CreatedTopic: &bot.CreatedTopic{ChatID: -1001, ThreadID: 5, Name: "Login bug"},
			}},
		},
		{
			name: "another person creates a topic",
			message: `"from":{"id":99},"message_thread_id":5,"is_topic_message":true,
"forum_topic_created":{"name":"Login bug"}`,
			want: []bot.Update{},
		},
		{
			name: "a message in a topic",
			message: `"from":{"id":7},"message_thread_id":5,"is_topic_message":true,"text":"hello",
"reply_to_message":{"forum_topic_created":{"name":"Login bug"}}`,
			want: []bot.Update{{
				PinLine: nil,
				Message: &bot.Message{
					ID: 1, ChatID: -1001, ThreadID: 5, Text: greeting, Caption: "", AlbumID: "",
					Attachments: nil, TopicMessage: true, TopicName: "Login bug",
				},
				Callback: nil, Rename: nil, CreatedTopic: nil,
			}},
		},
		{
			name:    "a reply in the General topic",
			message: `"from":{"id":7},"message_thread_id":5,"text":"hello"`,
			want: []bot.Update{{
				PinLine: nil,
				Message: &bot.Message{
					ID: 1, ChatID: -1001, ThreadID: 5, Text: greeting, Caption: "", AlbumID: "",
					Attachments: nil, TopicMessage: false, TopicName: "",
				},
				Callback: nil, Rename: nil, CreatedTopic: nil,
			}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(res, `{"ok":true,"result":[{"update_id":1,"message":{
"message_id":1,"chat":{"id":-1001},`+test.message+`}}]}`)
			}))
			defer server.Close()

			client := bot.New(server.URL, "123:tok", 7, nil)

			updates, err := client.Poll(t.Context())

			if err != nil || !reflect.DeepEqual(updates, test.want) {
				t.Fatalf("Poll() = %+v, %v, want %+v", updates, err, test.want)
			}
		})
	}
}

func TestPollDropsServiceMessages(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(res, `{"ok":true,"result":[
{"update_id":2,"message":{"message_id":2,"message_thread_id":5,"from":{"id":7},"chat":{"id":-1001},
 "forum_topic_edited":{"icon_custom_emoji_id":"x"}}},
{"update_id":3,"message":{"message_id":3,"message_thread_id":5,"from":{"id":7},"chat":{"id":-1001},
 "forum_topic_closed":{}}},
{"update_id":4,"message":{"message_id":4,"message_thread_id":5,"from":{"id":7},"chat":{"id":-1001},
 "forum_topic_reopened":{}}},
{"update_id":5,"message":{"message_id":5,"from":{"id":7},"chat":{"id":7},
 "pinned_message":{"message_id":2,"chat":{"id":7},"text":"hello"}}},
{"update_id":6,"message":{"message_id":6,"message_thread_id":5,"from":{"id":7},"chat":{"id":-1001},
 "sticker":{"file_id":"st"}}},
{"update_id":7,"message":{"message_id":7,"message_thread_id":5,"from":{"id":7},"chat":{"id":-1001},
 "text":"hello","reply_to_message":{"message_id":1,"forum_topic_created":{"name":"work"}}}}]}`)
	}))
	defer server.Close()

	client := bot.New(server.URL, "123:tok", 7, nil)

	updates, err := client.Poll(t.Context())

	if err != nil || len(updates) != 2 {
		t.Fatalf("Poll() = %d updates, %v, want the sticker and the reply", len(updates), err)
	}

	if updates[0].Message.ID != 6 || updates[1].Message.ID != 7 {
		t.Fatalf("Poll() = messages %d and %d, want 6 and 7",
			updates[0].Message.ID, updates[1].Message.ID)
	}
}

func TestPollGivesOnlyThePinLineOfTheBot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		from string
		want []bot.Update
	}{
		{"the bot", "123", []bot.Update{{
			PinLine: &bot.PinLine{ChatID: -1001, MessageID: 9, PinnedID: 8},
			Message: nil, Callback: nil, Rename: nil, CreatedTopic: nil,
		}}},
		{"the owner", "7", []bot.Update{}},
		{"another user", "99", []bot.Update{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(res, `{"ok":true,"result":[{"update_id":1,"message":{`+
					`"message_id":9,"message_thread_id":5,"from":{"id":`+test.from+`},`+
					`"chat":{"id":-1001},"pinned_message":{"message_id":8}}}]}`)
			}))
			defer server.Close()

			client := bot.New(server.URL, "123:tok", 7, nil)

			updates, err := client.Poll(t.Context())

			if err != nil || !reflect.DeepEqual(updates, test.want) {
				t.Fatalf("Poll() = %+v, %v, want %+v", updates, err, test.want)
			}
		})
	}
}
