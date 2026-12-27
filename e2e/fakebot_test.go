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
	threadBase     = 500
	methodDelete   = "deleteForumTopic"
	keyMessageID   = "message_id"
	keyChatID      = "chat_id"
	keyText        = "text"
	keyThread      = "message_thread_id"
	keyFileID      = "file_id"
	keyFileSize    = "file_size"
	keyFrom        = "from"
	keyChat        = "chat"
	keyMessage     = "message"
	keyName        = "name"
	ownerID        = 4242
	strangerID     = 9999
	mainChat       = ownerID
	methodSend     = "sendMessage"
	methodEdit     = "editMessageText"
	methodReact    = "setMessageReaction"
	pinLineBase    = 1000000
	keyReaction    = "reaction"
	reactionEyes   = `[{"emoji":"👀","type":"emoji"}]`
	reactionClear  = "[]"
	modeHTML       = "HTML"
	noticeOpen     = "⚙️ <i>"
	noticeClose    = "</i>"
	textStopped    = noticeOpen + "Stopped." + noticeClose
	textModePlan   = "Mode: Plan."
	textPaused     = noticeOpen + "tgc stopped. Write here to continue this session." + noticeClose
	textHello      = "You said: hello"
	textNoSessions = "No sessions. Send /new to start one."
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

func (c fakeCall) Reaction() string {
	reaction, err := json.Marshal(c.Params[keyReaction])
	if err != nil {
		return err.Error()
	}

	return string(reaction)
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
	files       map[string][]byte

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
		nextThread:  threadBase,
		deleted:     map[int]bool{},
		files:       map[string][]byte{},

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
	if strings.Contains(req.URL.Path, "/file/bot") {
		f.mutex.Lock()
		content := f.files[req.URL.Path[strings.LastIndex(req.URL.Path, "/files/")+len("/files/"):]]
		f.mutex.Unlock()

		_, _ = res.Write(content)

		return
	}

	params := f.readParams(req)

	method := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]

	if method == "getUpdates" {
		f.serveUpdates(res, params)

		return
	}

	f.mutex.Lock()
	f.calls = append(f.calls, fakeCall{Method: method, Params: params})

	var result any = true

	thread, _ := params[keyThread].(float64)

	if (method == methodSend || method == methodDelete) && f.threadGone(method, int(thread)) {
		f.mutex.Unlock()
		res.WriteHeader(http.StatusBadRequest)
		_, _ = res.Write([]byte(
			`{"ok":false,"error_code":400,"description":"Bad Request: message thread not found"}`,
		))

		return
	}

	switch method {
	case methodSend:
		if f.unknownReply(params) {
			f.mutex.Unlock()
			res.WriteHeader(http.StatusBadRequest)
			_, _ = res.Write([]byte(
				`{"ok":false,"error_code":400,"description":"Bad Request: message to be replied not found"}`,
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
		result = map[string]any{"message_thread_id": f.nextThread, keyName: params[keyName]}
	case methodDelete:
		f.deleted[int(thread)] = true
	case "getMe":
		result = map[string]any{"id": 1, "username": "tgc_bot"}
	case "pinChatMessage":
		f.queuePinLine(req.URL.Path, params)
	case "getFile":
		fileID, _ := params[keyFileID].(string)
		result = map[string]any{keyFileID: fileID, "file_path": "files/" + fileID}
	case "sendPhoto", "sendDocument", "sendVoice":
		f.nextMessage++
		result = map[string]any{keyMessageID: f.nextMessage}
	}

	f.mutex.Unlock()

	body, err := json.Marshal(map[string]any{"ok": true, "result": result})
	if err == nil {
		_, _ = res.Write(body)
	}
}

func (f *fakeBotAPI) ServeFile(fileID string, content []byte) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.files[fileID] = content
}

func (f *fakeBotAPI) SayFile(
	chatID, threadID, fromID, messageID int, caption, field string, attachment any,
) {
	f.SayAlbumPart(chatID, threadID, fromID, messageID, "", caption, field, attachment)
}

func (f *fakeBotAPI) SayAlbumPart(
	chatID, threadID, fromID, messageID int, album, caption, field string, attachment any,
) {
	message := map[string]any{
		keyMessageID: messageID,
		keyFrom:      map[string]any{"id": fromID},
		keyChat:      map[string]any{"id": chatID},
		field:        attachment,
	}
	if caption != "" {
		message["caption"] = caption
	}

	if album != "" {
		message["media_group_id"] = album
	}

	if threadID != 0 {
		message["message_thread_id"] = threadID
		message["is_topic_message"] = true
	}

	f.push(map[string]any{keyMessage: message})
}

func (f *fakeBotAPI) AddTopic() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.nextThread++

	return f.nextThread
}

func (f *fakeBotAPI) CreateTopicByOwner(chatID int, name string) int {
	threadID := f.AddTopic()

	f.push(map[string]any{keyMessage: map[string]any{
		keyMessageID:          threadID,
		keyFrom:               map[string]any{"id": ownerID},
		keyChat:               map[string]any{"id": chatID},
		keyThread:             threadID,
		"is_topic_message":    true,
		"forum_topic_created": map[string]any{keyName: name},
	}})

	return threadID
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

func (f *fakeBotAPI) DeleteTopicByHand(threadID int) {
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
	f.SayWithID(chatID, threadID, fromID, 1, text)
}

func (f *fakeBotAPI) SayWithID(chatID, threadID, fromID, messageID int, text string) {
	message := map[string]any{
		keyMessageID: messageID,
		keyFrom:      map[string]any{"id": fromID},
		keyChat:      map[string]any{"id": chatID},
	}
	if text != "" {
		message["text"] = text
	} else {
		message["sticker"] = map[string]any{keyFileID: "x"}
	}

	if threadID != 0 {
		message["message_thread_id"] = threadID
		message["is_topic_message"] = true
	}

	f.push(map[string]any{keyMessage: message})
}

func (f *fakeBotAPI) RenameTopic(chatID, threadID, fromID int, name string) {
	f.push(map[string]any{keyMessage: map[string]any{
		keyMessageID:         1,
		keyFrom:              map[string]any{"id": fromID},
		keyChat:              map[string]any{"id": chatID},
		keyThread:            threadID,
		"forum_topic_edited": map[string]any{keyName: name},
	}})
}

func (f *fakeBotAPI) Tap(chatID, threadID, fromID, messageID int, data string) {
	message := map[string]any{keyMessageID: messageID, keyChat: map[string]any{"id": chatID}}
	if threadID != 0 {
		message["message_thread_id"] = threadID
	}

	f.push(map[string]any{"callback_query": map[string]any{
		"id": "cb" + data, keyFrom: map[string]any{"id": fromID}, "data": data, keyMessage: message,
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

func (f *fakeBotAPI) WaitSendOrEdit(t *testing.T, match func(call fakeCall) bool) fakeCall {
	t.Helper()

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		for _, call := range f.Sequence() {
			if (call.Method == methodSend || call.Method == methodEdit) && match(call) {
				return call
			}
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("no send or edit call matched; calls so far: %+v", f.Sequence())

	return fakeCall{Method: "", Params: nil}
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

func (f *fakeBotAPI) WaitReaction(t *testing.T, messageID int, reaction string) fakeCall {
	t.Helper()

	return f.WaitCall(t, methodReact, func(call fakeCall) bool {
		return call.Params[keyMessageID] == float64(messageID) && call.Reaction() == reaction
	})
}

func (f *fakeBotAPI) readParams(req *http.Request) map[string]any {
	params := map[string]any{}

	if !strings.HasPrefix(req.Header.Get("Content-Type"), "multipart/") {
		data, _ := io.ReadAll(req.Body)

		_ = json.Unmarshal(data, &params)

		return params
	}

	form, _ := req.MultipartReader()

	for part, partErr := form.NextPart(); partErr == nil; part, partErr = form.NextPart() {
		value, _ := io.ReadAll(part)

		switch number, numberErr := strconv.ParseInt(string(value), 10, 64); {
		case part.FileName() != "":
			params["file_name"] = part.FileName()
			params["file_field"] = part.FormName()
			params["file_bytes"] = string(value)
		case numberErr == nil:
			params[part.FormName()] = float64(number)
		default:
			params[part.FormName()] = string(value)
		}
	}

	return params
}

func (f *fakeBotAPI) threadGone(method string, thread int) bool {
	unknown := thread <= threadBase || thread > f.nextThread

	return f.deleted[thread] || unknown && (method == methodDelete || thread != 0)
}

func (f *fakeBotAPI) unknownReply(params map[string]any) bool {
	reply, _ := params["reply_parameters"].(map[string]any)
	replyID, _ := reply[keyMessageID].(float64)
	allowed, _ := reply["allow_sending_without_reply"].(bool)

	return reply != nil && replyID != 0 && int(replyID) > f.nextMessage && !allowed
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

func (f *fakeBotAPI) queuePinLine(path string, params map[string]any) {
	token, _, _ := strings.Cut(strings.TrimPrefix(path, "/bot"), ":")
	botID, _ := strconv.Atoi(token)
	pinned, _ := params[keyMessageID].(float64)

	f.queue(map[string]any{keyMessage: map[string]any{
		keyMessageID:     pinLineBase + int(pinned),
		keyFrom:          map[string]any{"id": botID},
		keyChat:          map[string]any{"id": params[keyChatID]},
		"pinned_message": map[string]any{keyMessageID: params[keyMessageID]},
	}})
}

func (f *fakeBotAPI) push(update map[string]any) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.queue(update)
}

func (f *fakeBotAPI) queue(update map[string]any) {
	update["update_id"] = f.nextUpdate
	f.nextUpdate++
	f.updates = append(f.updates, update)
}
