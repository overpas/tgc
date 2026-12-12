package bot

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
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
		Format: FormatNotice, Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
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
		Format: FormatNotice, Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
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

func TestSendQueueKeepsTheGearInTheNoticeWhenTelegramRefusesTheMarkup(t *testing.T) {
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

		if len(bodies) == 1 {
			res.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(res, `{"ok":false,"error_code":400,`+
				`"description":"Bad Request: can't parse entities: Unsupported start tag"}`)

			return
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)
	queue := newSendQueue(client, systemClock{}, func(error) {}, func(int64, int64) {}, func(int64) {})

	_, err := queue.Send(Outgoing{
		ChatID: -1001, ThreadID: 55, Text: "x < y",
		Format: FormatNotice, Urgent: false, Silent: false, ReplyTo: 0, Rows: nil,
	})
	if err != nil {
		t.Fatal(err)
	}

	queue.process(t.Context())

	mutex.Lock()
	defer mutex.Unlock()

	_, has := bodies[len(bodies)-1]["parse_mode"]

	if has || len(bodies) != 2 || bodies[1]["text"] != "⚙️ x < y" {
		t.Fatalf("bodies = %v, want a second plain body %q", bodies, "⚙️ x < y")
	}
}

func TestNoteOnANoticeKeepsTheGearAndTheItalicAndFitsOneMessage(t *testing.T) {
	t.Parallel()

	receipt := &Receipt{
		chatID: 1, threadID: 0, id: atomic.Int64{}, lastPart: strings.Repeat("a", messageLimit),
		lastBlocks: nil, format: FormatNotice,
	}

	got := receipt.noted("Done <1>")

	if !strings.HasPrefix(got, "⚙️ <i>a") || !strings.HasSuffix(got, "\n\nDone &lt;1&gt;</i>") ||
		visibleUnits(got) > messageLimit {
		t.Fatalf("noted() has %d units and ends with %q, want one italic gear message that fits",
			visibleUnits(got), got[len(got)-30:])
	}
}
