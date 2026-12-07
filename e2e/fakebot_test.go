//go:build e2e

package e2e_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	keyMessageID = "message_id"
	keyChatID    = "chat_id"
	keyText      = "text"
	keyThread    = "message_thread_id"
	ownerID      = 4242
	strangerID   = 9999
	mainChat     = ownerID
	methodSend   = "sendMessage"
	methodEdit   = "editMessageText"
	modeHTML     = "HTML"
	textStopped  = "Stopped."
	textModePlan = "Mode: Plan."
	textPaused   = "tgc stopped. Write here to continue this session."
	textHello    = "You said: hello"
)

type fakeCall struct {
	Method string
	Params map[string]any
}

type fakeButton struct {
	Text string
	Data string
}

func (c fakeCall) Text() string {
	text, _ := c.Params[keyText].(string)

	return text
}

func (c fakeCall) ButtonData(text string) string {
	for _, row := range c.Buttons() {
		if row[0].Text == text {
			return row[0].Data
		}
	}

	return ""
}

func (c fakeCall) Thread() int {
	thread, _ := c.Params[keyThread].(float64)

	return int(thread)
}

func (c fakeCall) Chat() int {
	chat, _ := c.Params[keyChatID].(float64)

	return int(chat)
}

func (c fakeCall) Buttons() [][]fakeButton {
	markup, _ := c.Params["reply_markup"].(map[string]any)
	rows, _ := markup["inline_keyboard"].([]any)
	found := make([][]fakeButton, 0, len(rows))

	for _, row := range rows {
		cells, _ := row.([]any)
		line := make([]fakeButton, 0, len(cells))

		for _, cell := range cells {
			button, _ := cell.(map[string]any)
			text, _ := button["text"].(string)
			data, _ := button["callback_data"].(string)
			line = append(line, fakeButton{Text: text, Data: data})
		}

		found = append(found, line)
	}

	return found
}

type fakeBotAPI struct {
	server      *httptest.Server
	mutex       sync.Mutex
	calls       []fakeCall
	updates     []map[string]any
	nextUpdate  int
	nextMessage int
	nextThread  int
	deleted     map[int]bool

	refuseToken bool
	goneChat    int
	limitEdit   bool
}

func newFakeBotAPI() *fakeBotAPI {
	fake := &fakeBotAPI{
		server:      nil,
		mutex:       sync.Mutex{},
		calls:       nil,
		updates:     nil,
		nextUpdate:  1,
		nextMessage: 100,
		nextThread:  500,
		deleted:     map[int]bool{},

		refuseToken: false,
		goneChat:    0,
		limitEdit:   false,
	}
	fake.server = httptest.NewServer(fake)

	return fake
}

func (f *fakeBotAPI) URL() string {
	return f.server.URL
}

func (f *fakeBotAPI) Close() {
	f.server.Close()
}

func (f *fakeBotAPI) ServeHTTP(res http.ResponseWriter, req *http.Request) {
	data, _ := io.ReadAll(req.Body)

	var params map[string]any

	_ = json.Unmarshal(data, &params)

	method := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]

	if method == "getUpdates" {
		f.serveUpdates(res, params)

		return
	}

	f.mutex.Lock()
	f.calls = append(f.calls, fakeCall{Method: method, Params: params})

	var result any = true

	switch method {
	case methodSend:
		if thread, _ := params[keyThread].(float64); f.deleted[int(thread)] {
			f.mutex.Unlock()
			res.WriteHeader(http.StatusBadRequest)
			_, _ = res.Write([]byte(
				`{"ok":false,"error_code":400,"description":"Bad Request: message thread not found"}`,
			))

			return
		}

		f.nextMessage++
		result = map[string]any{keyMessageID: f.nextMessage}
	case methodEdit:
		if f.limitEdit {
			f.limitEdit = false
			f.mutex.Unlock()
			res.WriteHeader(http.StatusTooManyRequests)
			_, _ = res.Write([]byte(`{"ok":false,"error_code":429,` +
				`"description":"Too Many Requests: retry after 2","parameters":{"retry_after":2}}`))

			return
		}

		result = map[string]any{keyMessageID: params[keyMessageID]}
	case "createForumTopic":
		if chat, _ := params[keyChatID].(float64); int(chat) == f.goneChat {
			f.mutex.Unlock()
			res.WriteHeader(http.StatusBadRequest)
			_, _ = res.Write([]byte(
				`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`,
			))

			return
		}

		f.nextThread++
		result = map[string]any{"message_thread_id": f.nextThread, "name": params["name"]}
	case "deleteForumTopic":
		thread, _ := params[keyThread].(float64)
		if f.deleted[int(thread)] || int(thread) <= 500 || int(thread) > f.nextThread {
			f.mutex.Unlock()
			res.WriteHeader(http.StatusBadRequest)
			_, _ = res.Write([]byte(
				`{"ok":false,"error_code":400,"description":"Bad Request: message thread not found"}`,
			))

			return
		}

		f.deleted[int(thread)] = true
	case "getMe":
		result = map[string]any{"id": 1, "username": "tgc_bot"}
	}

	f.mutex.Unlock()

	body, err := json.Marshal(map[string]any{"ok": true, "result": result})
	if err == nil {
		_, _ = res.Write(body)
	}
}

func (f *fakeBotAPI) RateLimitNextEdit() {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.limitEdit = true
}

func (f *fakeBotAPI) Sequence() []fakeCall {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return append([]fakeCall(nil), f.calls...)
}

func (f *fakeBotAPI) ForgetTopic(threadID int) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.deleted[threadID] = true
}

func (f *fakeBotAPI) DeleteChat(chatID int) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.goneChat = chatID
}

func (f *fakeBotAPI) Say(chatID, threadID, fromID int, text string) {
	message := map[string]any{
		keyMessageID: 1, "from": map[string]any{"id": fromID}, "chat": map[string]any{"id": chatID},
	}
	if text != "" {
		message["text"] = text
	} else {
		message["sticker"] = map[string]any{"file_id": "x"}
	}

	if threadID != 0 {
		message["message_thread_id"] = threadID
	}

	f.push(map[string]any{"message": message})
}

func (f *fakeBotAPI) Tap(chatID, threadID, fromID, messageID int, data string) {
	message := map[string]any{keyMessageID: messageID, "chat": map[string]any{"id": chatID}}
	if threadID != 0 {
		message["message_thread_id"] = threadID
	}

	f.push(map[string]any{"callback_query": map[string]any{
		"id": "cb" + data, "from": map[string]any{"id": fromID}, "data": data, "message": message,
	}})
}

func (f *fakeBotAPI) Calls(method string) []fakeCall {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	var found []fakeCall

	for _, call := range f.calls {
		if call.Method == method {
			found = append(found, call)
		}
	}

	return found
}

func (f *fakeBotAPI) WaitCall(
	t *testing.T, method string, match func(call fakeCall) bool,
) fakeCall {
	t.Helper()

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		for _, call := range f.Calls(method) {
			if match(call) {
				return call
			}
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("no %s call matched; calls so far: %+v", method, f.Calls(method))

	return fakeCall{Method: "", Params: nil}
}

func (f *fakeBotAPI) WaitSent(t *testing.T, thread int, text string) fakeCall {
	t.Helper()

	return f.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == thread && call.Text() == text
	})
}

func (f *fakeBotAPI) WaitSentWith(t *testing.T, thread int, fragment string) fakeCall {
	t.Helper()

	return f.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Thread() == thread && strings.Contains(call.Text(), fragment)
	})
}

func (f *fakeBotAPI) WaitThreadCall(t *testing.T, method string, thread int) fakeCall {
	t.Helper()

	return f.WaitCall(t, method, func(call fakeCall) bool { return call.Thread() == thread })
}

func (f *fakeBotAPI) WaitPicker(t *testing.T) fakeCall {
	t.Helper()

	return f.WaitCall(t, methodSend, func(call fakeCall) bool { return len(call.Buttons()) > 0 })
}

func (f *fakeBotAPI) WaitStarted(t *testing.T, thread int) {
	t.Helper()

	f.WaitCall(t, methodSend, func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Session started: https://t.me/c/") &&
			strings.HasSuffix(call.Text(), "/"+strconv.Itoa(thread))
	})
}

func (f *fakeBotAPI) serveUpdates(res http.ResponseWriter, params map[string]any) {
	if f.refuseToken {
		res.WriteHeader(http.StatusUnauthorized)
		_, _ = res.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))

		return
	}

	offset, _ := params["offset"].(float64)
	deadline := time.Now().Add(300 * time.Millisecond)

	for {
		f.mutex.Lock()

		var ready []map[string]any

		f.updates = slices.DeleteFunc(f.updates, func(update map[string]any) bool {
			id, _ := update["update_id"].(int)

			return float64(id) < offset
		})

		for _, update := range f.updates {
			if id, _ := update["update_id"].(int); float64(id) >= offset {
				ready = append(ready, update)
			}
		}

		f.mutex.Unlock()

		if len(ready) > 0 || time.Now().After(deadline) {
			body, err := json.Marshal(map[string]any{"ok": true, "result": ready})
			if err == nil {
				_, _ = res.Write(body)
			}

			return
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func (f *fakeBotAPI) push(update map[string]any) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	update["update_id"] = f.nextUpdate
	f.nextUpdate++
	f.updates = append(f.updates, update)
}
