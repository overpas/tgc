package bot

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestDeliverSendsHTMLAndSilentFlagsOnTheWire(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var body map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		mutex.Lock()
		defer mutex.Unlock()

		_ = json.Unmarshal(data, &body)

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":7}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	messageID, err := client.deliver(t.Context(), delivery{
		chatID: -1001, threadID: 5, messageID: 0, text: "<b>hi</b>",
		formatted: true, silent: true, rows: nil,
	})

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || messageID != 7 || body["parse_mode"] != "HTML" ||
		body["disable_notification"] != true || body["text"] != "<b>hi</b>" {
		t.Fatalf("deliver() = %d, %v with body %v", messageID, err, body)
	}
}

func TestDeliverSendsPlainTextAgainWhenTelegramRefusesTheFormat(t *testing.T) {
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

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":8}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	messageID, err := client.deliver(t.Context(), delivery{
		chatID: -1001, threadID: 0, messageID: 0, text: "<b>a &lt; b</b>",
		formatted: true, silent: false, rows: nil,
	})

	mutex.Lock()
	defer mutex.Unlock()

	if err != nil || messageID != 8 || len(bodies) != 2 {
		t.Fatalf("deliver() = %d, %v after %d calls, want success after 2", messageID, err, len(bodies))
	}

	if _, has := bodies[1]["parse_mode"]; has || bodies[1]["text"] != "a < b" {
		t.Fatalf("second body = %v, want the plain text with no parse_mode", bodies[1])
	}
}

func TestDeliverCountsAnEditThatChangesNothingAsDone(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)

		res.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(res, `{"ok":false,"error_code":400,`+
			`"description":"Bad Request: message is not modified: specified new message content"}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	messageID, err := client.deliver(t.Context(), delivery{
		chatID: -1001, threadID: 0, messageID: 9, text: "same",
		formatted: false, silent: false, rows: nil,
	})

	if err != nil || messageID != 9 {
		t.Fatalf("deliver() = %d, %v, want the message id and no error", messageID, err)
	}
}

func TestRequestReturnsTheWaitOfTooManyRequestsWhenQueued(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)

		res.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(res, `{"ok":false,"error_code":429,`+
			`"description":"Too Many Requests","parameters":{"retry_after":4}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	_, err := client.deliver(t.Context(), delivery{
		chatID: 1, threadID: 0, messageID: 0, text: "x", formatted: false, silent: false,
		rows: nil,
	})

	var waiting *tooManyError

	if !errors.As(err, &waiting) || waiting.wait != 4*time.Second {
		t.Fatalf("deliver() error = %v, want a wait of 4s", err)
	}
}

const answerSent = "sent"

func TestProbeTopicRepliesToAMissingMessageAndReadsEachAnswer(t *testing.T) {
	t.Parallel()

	answers := map[string]string{
		"live": `{"ok":false,"error_code":400,` +
			`"description":"Bad Request: message to be replied not found"}`,
		"gone": `{"ok":false,"error_code":400,` +
			`"description":"Bad Request: message thread not found"}`,
		answerSent: `{"ok":true,"result":{"message_id":7}}`,
	}

	var mutex sync.Mutex

	var body map[string]any

	answer := "live"

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		mutex.Lock()
		defer mutex.Unlock()

		_ = json.Unmarshal(data, &body)

		if answer != answerSent {
			res.WriteHeader(http.StatusBadRequest)
		}

		_, _ = io.WriteString(res, answers[answer])
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	live := client.probeTopic(t.Context(), -1001, 5)

	mutex.Lock()
	reply, _ := body["reply_parameters"].(map[string]any)
	sentBody := body
	answer = "gone"
	mutex.Unlock()

	gone := client.probeTopic(t.Context(), -1001, 5)

	mutex.Lock()
	answer = answerSent
	mutex.Unlock()

	posted := client.probeTopic(t.Context(), -1001, 5)

	if live != nil || !errors.Is(gone, ErrTopicGone) || !errors.Is(posted, ErrProbePosted) ||
		reply["message_id"] != float64(probeReplyID) || reply["allow_sending_without_reply"] != false ||
		sentBody["disable_notification"] != true || sentBody["message_thread_id"] != float64(5) {
		t.Fatalf("probes = %v, %v, %v with body %v", live, gone, posted, sentBody)
	}
}
