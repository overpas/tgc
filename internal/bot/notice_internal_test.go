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

func TestSendQueueSendsANoticeAfterTheGearInItalicWithItsTextEscaped(t *testing.T) {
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
	queue := newSendQueue(client, systemClock{}, func(error) {}, func(int64, int64) {}, func(int64) {})

	_, err := queue.Send(Outgoing{
		ChatID: -1001, ThreadID: 55, Text: "Cannot reach the session: a <b> & c",
		Markdown: false, Notice: true, Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	want := "⚙️ <i>Cannot reach the session: a &lt;b&gt; &amp; c</i>"
	if len(bodies) != 1 || bodies[0]["text"] != want || bodies[0]["parse_mode"] != "HTML" {
		t.Fatalf("bodies = %v, want one HTML message %q", bodies, want)
	}
}

func TestSendQueueSplitsALongNoticeSoThatEachPartWithItsGearFitsOneMessage(t *testing.T) {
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
	queue := newSendQueue(client, systemClock{}, func(error) {}, func(int64, int64) {}, func(int64) {})

	_, err := queue.Send(Outgoing{
		ChatID: -1001, ThreadID: 55, Text: "Error: " + strings.Repeat("a", 4993),
		Markdown: false, Notice: true, Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	first := "⚙️ <i>Error: " + strings.Repeat("a", 4086) + "</i>"
	second := "⚙️ <i>" + strings.Repeat("a", 907) + "</i>"

	if len(bodies) != 2 || bodies[0]["text"] != first || bodies[1]["text"] != second {
		t.Fatalf("bodies = %d, want 2 parts of 4093 characters and 907 characters, each after the gear",
			len(bodies))
	}
}
