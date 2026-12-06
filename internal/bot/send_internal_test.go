package bot

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestSendQueueCarriesThreadAndKeyboardOnTheWire(t *testing.T) {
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

	client := New(server.URL, "123:tok", 7, nil)
	queue := newSendQueue(client, systemClock{}, func(error) {})
	rows := [][]Button{{{Text: "Allow", Data: "a:1"}, {Text: "Refuse", Data: "r:1"}}}

	receipt, err := queue.Send(Outgoing{
		ChatID: -1001, ThreadID: 55, Text: "hello", Markdown: false, Urgent: true, Rows: rows,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	if receipt.messageID() != 42 || path != "/bot123:tok/sendMessage" {
		t.Fatalf("message id = %d, path = %q", receipt.messageID(), path)
	}

	if body["chat_id"] != float64(-1001) || body["message_thread_id"] != float64(55) ||
		body["text"] != "hello" {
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

func TestSendQueueSplitsLongTextAtLineBreakWithTheKeyboardOnTheLastPart(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var bodies []map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		var body map[string]any

		_ = json.Unmarshal(data, &body)

		mutex.Lock()
		defer mutex.Unlock()

		bodies = append(bodies, body)

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)
	queue := newSendQueue(client, systemClock{}, func(error) {})
	first := strings.Repeat("a", 4000)
	second := strings.Repeat("b", 3000)
	rows := [][]Button{{{Text: "Allow", Data: "a:1"}}}

	_, err := queue.Send(Outgoing{
		ChatID: -1001, ThreadID: 55, Text: first + "\n" + second, Markdown: false, Urgent: false,
		Rows: rows,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	if len(bodies) != 2 || bodies[0]["text"] != first || bodies[1]["text"] != second {
		t.Fatalf("bodies = %d, want 2 parts split at the line break", len(bodies))
	}

	_, firstSilent := bodies[0]["disable_notification"]
	_, firstKeyboard := bodies[0]["reply_markup"]

	if firstSilent || firstKeyboard || bodies[1]["disable_notification"] != true ||
		bodies[1]["reply_markup"] == nil || bodies[1]["message_thread_id"] != float64(55) {
		t.Fatalf("bodies = %v, want the later part silent with the keyboard", bodies)
	}
}
