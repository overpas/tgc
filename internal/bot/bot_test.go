package bot_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/bot"
)

const greeting = "hello"

func TestSendCarriesThreadAndKeyboard(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var path string

	var body map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		mutex.Lock()
		defer mutex.Unlock()

		path = req.URL.Path
		_ = json.Unmarshal(data, &body)

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":42}}`)
	}))
	defer server.Close()

	client := bot.New(server.URL, "123:tok", 7, nil)
	rows := [][]bot.Button{{{Text: "Allow", Data: "a:1"}, {Text: "Refuse", Data: "r:1"}}}

	messageID, err := client.Send(t.Context(), -1001, 55, greeting, rows)

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || messageID != 42 {
		t.Fatalf("Send() = %d, %v", messageID, err)
	}

	if path != "/bot123:tok/sendMessage" {
		t.Fatalf("path = %q", path)
	}

	if body["chat_id"] != float64(-1001) || body["message_thread_id"] != float64(55) ||
		body["text"] != greeting {
		t.Fatalf("body = %v", body)
	}

	markup, marshalErr := json.Marshal(body["reply_markup"])
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}

	want := `{"inline_keyboard":[[{"callback_data":"a:1","text":"Allow"},` +
		`{"callback_data":"r:1","text":"Refuse"}]]}`

	if string(markup) != want {
		t.Fatalf("reply_markup = %s, want %s", markup, want)
	}
}

func TestSendSplitsLongTextAtLineBreak(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var texts []string

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		var body map[string]any

		_ = json.Unmarshal(data, &body)

		mutex.Lock()
		defer mutex.Unlock()

		text, _ := body["text"].(string)
		texts = append(texts, text)

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer server.Close()

	client := bot.New(server.URL, "123:tok", 7, nil)
	first := strings.Repeat("a", 4000)
	second := strings.Repeat("b", 3000)

	_, err := client.Send(t.Context(), -1001, 0, first+"\n"+second, nil)

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil {
		t.Fatal(err)
	}

	if len(texts) != 2 || texts[0] != first || texts[1] != second {
		t.Fatalf("texts = %d parts, want 2 split at the line break", len(texts))
	}
}

func TestSendRetriesAfterTransportError(t *testing.T) {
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

	messageID, err := client.Send(t.Context(), -1001, 0, "hi", nil)

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || messageID != 8 || calls != 2 {
		t.Fatalf("Send() = %d, %v after %d calls", messageID, err, calls)
	}

	if len(notes) != 1 || !strings.Contains(notes[0], "Telegram cannot be reached") {
		t.Fatalf("notes = %v, want one line that says Telegram cannot be reached", notes)
	}
}

func TestSendRetriesAfterServerError(t *testing.T) {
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

	messageID, err := client.Send(t.Context(), -1001, 0, "hi", nil)

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || messageID != 6 || calls != 2 {
		t.Fatalf("Send() = %d, %v after %d calls", messageID, err, calls)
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

	messageID, err := client.Send(t.Context(), -1001, 0, "hi", nil)

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || messageID != 9 || calls != 2 {
		t.Fatalf("Send() = %d, %v after %d calls", messageID, err, calls)
	}

	if elapsed := time.Since(start); elapsed < time.Second {
		t.Fatalf("Send() came back after %v, want the wait of retry_after", elapsed)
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
		updates[1].Callback.Data != "a:1" || updates[1].Callback.ChatID != -1001 {
		t.Fatalf("updates = %+v", updates)
	}

	if len(offsets) != 2 || offsets[0] != 0 || offsets[1] != 14 {
		t.Fatalf("offsets = %v, want 0 then 14", offsets)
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

func TestAPIErrorMatchesSentinels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		err    error
		target error
		want   bool
	}{
		{
			name:   "chat not found",
			err:    &bot.APIError{Code: 400, Description: "Bad Request: chat not found"},
			target: bot.ErrChatGone,
			want:   true,
		},
		{
			name: "bot was kicked",
			err: &bot.APIError{
				Code: 403, Description: "Forbidden: bot was kicked from the supergroup chat",
			},
			target: bot.ErrChatGone,
			want:   true,
		},
		{
			name: "bot is not a member",
			err: &bot.APIError{
				Code: 403, Description: "Forbidden: bot is not a member of the supergroup chat",
			},
			target: bot.ErrChatGone,
			want:   true,
		},
		{
			name: "not enough rights",
			err: &bot.APIError{
				Code: 400, Description: "Bad Request: not enough rights to create a topic",
			},
			target: bot.ErrChatGone,
			want:   false,
		},
		{
			name:   "chat is not a forum",
			err:    &bot.APIError{Code: 400, Description: "Bad Request: the chat is not a forum"},
			target: bot.ErrChatGone,
			want:   false,
		},
		{
			name:   "other forbidden",
			err:    &bot.APIError{Code: 403, Description: "Forbidden: bot can't initiate conversation"},
			target: bot.ErrChatGone,
			want:   false,
		},
		{
			name:   "unauthorized",
			err:    &bot.APIError{Code: 401, Description: "Unauthorized"},
			target: bot.ErrTokenRefused,
			want:   true,
		},
		{
			name:   "conflict",
			err:    &bot.APIError{Code: 409, Description: "Conflict: terminated by other getUpdates"},
			target: bot.ErrUpdatesTaken,
			want:   true,
		},
		{
			name:   "conflict is not a refused token",
			err:    &bot.APIError{Code: 409, Description: "Conflict"},
			target: bot.ErrTokenRefused,
			want:   false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := errors.Is(test.err, test.target); got != test.want {
				t.Fatalf("errors.Is(%v, %v) = %v, want %v", test.err, test.target, got, test.want)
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
