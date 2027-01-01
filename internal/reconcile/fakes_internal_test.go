package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/session/owned"
	"github.com/overpas/tgc/internal/store"
)

const (
	noticeOpen  = "⚙️ <i>"
	noticeClose = "</i>"
)

var (
	errPostRefused = errors.New("the post is refused")
	errNetwork     = errors.New("network down")
)

type telegramCall struct {
	method string
	params map[string]any
}

func (c telegramCall) text() string {
	text, _ := c.params["text"].(string)

	return text
}

func (c telegramCall) thread() int64 {
	thread, _ := c.params["message_thread_id"].(float64)

	return int64(thread)
}

func (c telegramCall) name() string {
	name, _ := c.params["name"].(string)

	return name
}

func (c telegramCall) buttons() map[string]string {
	markup, _ := c.params["reply_markup"].(map[string]any)
	rows, _ := markup["inline_keyboard"].([]any)
	buttons := map[string]string{}

	for _, row := range rows {
		cells, _ := row.([]any)

		for _, cell := range cells {
			button, _ := cell.(map[string]any)
			label, _ := button["text"].(string)
			data, _ := button["callback_data"].(string)
			buttons[label] = data
		}
	}

	return buttons
}

type fakeTelegram struct {
	server      *httptest.Server
	mutex       sync.Mutex
	calls       []telegramCall
	nextMessage int64
	nextThread  int64
}

func (f *fakeTelegram) ServeHTTP(res http.ResponseWriter, req *http.Request) {
	if strings.Contains(req.URL.Path, "/file/bot") {
		_, _ = io.WriteString(res, "file bytes")

		return
	}

	var params map[string]any

	if strings.HasPrefix(req.Header.Get("Content-Type"), "multipart/") {
		params = map[string]any{}
		form, _ := req.MultipartReader()

		for part, partErr := form.NextPart(); partErr == nil; part, partErr = form.NextPart() {
			value, _ := io.ReadAll(part)

			switch number, numberErr := strconv.ParseInt(string(value), 10, 64); {
			case part.FileName() != "":
				params["file_name"] = part.FileName()
				params["file_field"] = part.FormName()
			case numberErr == nil:
				params[part.FormName()] = float64(number)
			default:
				params[part.FormName()] = string(value)
			}
		}
	} else {
		data, _ := io.ReadAll(req.Body)

		_ = json.Unmarshal(data, &params)
	}

	method := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]

	f.mutex.Lock()
	f.calls = append(f.calls, telegramCall{method: method, params: params})

	var result any = true

	if method == "getFile" {
		fileID, _ := params["file_id"].(string)
		if strings.HasPrefix(fileID, "broken") {
			f.mutex.Unlock()

			res.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(
				res, `{"ok":false,"error_code":400,"description":"Bad Request: wrong file_id"}`,
			)

			return
		}

		result = map[string]any{"file_id": fileID, "file_path": "files/" + fileID}
	}

	switch method {
	case methodSendMessage:
		f.nextMessage++
		result = map[string]any{"message_id": f.nextMessage}
	case methodCreateTopic:
		f.nextThread++
		result = map[string]any{"message_thread_id": f.nextThread}
	case "editMessageText":
		result = map[string]any{"message_id": params["message_id"]}
	}

	f.mutex.Unlock()

	body, err := json.Marshal(map[string]any{"ok": true, "result": result})
	if err != nil {
		res.WriteHeader(http.StatusInternalServerError)

		return
	}

	_, _ = res.Write(body)
}

func (f *fakeTelegram) all(method string) []telegramCall {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	var found []telegramCall

	for _, call := range f.calls {
		if call.method == method {
			found = append(found, call)
		}
	}

	return found
}

func (f *fakeTelegram) waitFor(
	t *testing.T, method string, match func(call telegramCall) bool,
) telegramCall {
	t.Helper()

	deadline := time.Now().Add(15 * time.Second)

	for time.Now().Before(deadline) {
		for _, call := range f.all(method) {
			if match(call) {
				return call
			}
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("no %s call matched; calls: %+v", method, f.all(method))

	return telegramCall{method: "", params: nil}
}

func (f *fakeTelegram) waitForSendOrEdit(
	t *testing.T, match func(call telegramCall) bool,
) {
	t.Helper()

	deadline := time.Now().Add(15 * time.Second)

	for time.Now().Before(deadline) {
		for _, method := range []string{methodSendMessage, methodEdit} {
			if slices.ContainsFunc(f.all(method), match) {
				return
			}
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("no send or edit call matched; calls: %+v", f.all(methodSendMessage))
}

const editTopicMethod = "editForumTopic"

type deskPost struct {
	group    provision.Group
	threadID int64
	text     string
}

type fakeAccount struct {
	mutex      sync.Mutex
	created    int
	addFails   int
	added      int
	linked     int
	lastTitle  string
	posts      []deskPost
	failOnPost int
}

func (a *fakeAccount) CreateGroup(
	_ context.Context, title, _ string, _ bool,
) (provision.Group, error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	a.created++
	a.lastTitle = title

	return provision.Group{ChannelID: int64(700 + a.created), AccessHash: 9}, nil
}

func (a *fakeAccount) AddBot(context.Context, provision.Group, string, bool) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	if a.addFails > 0 {
		a.addFails--

		return errNetwork
	}

	a.added++

	return nil
}

func (a *fakeAccount) Link(context.Context, int64, provision.Peer) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	a.linked++

	return nil
}

func (a *fakeAccount) PostToTopic(
	_ context.Context, group provision.Group, threadID int64, text string,
) (int64, error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	if a.failOnPost != 0 && len(a.posts)+1 == a.failOnPost {
		a.failOnPost = 0

		return 0, errPostRefused
	}

	a.posts = append(a.posts, deskPost{group: group, threadID: threadID, text: text})

	return int64(900000 + len(a.posts)), nil
}

func (a *fakeAccount) posted() []deskPost {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	return append([]deskPost(nil), a.posts...)
}

type refusingTelegram struct {
	*fakeTelegram

	refuses     func(method string, params map[string]any) bool
	code        int
	description string
}

func (r refusingTelegram) ServeHTTP(res http.ResponseWriter, req *http.Request) {
	data, _ := io.ReadAll(req.Body)

	var params map[string]any

	_ = json.Unmarshal(data, &params)

	method := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
	if r.refuses(method, params) {
		res.WriteHeader(r.code)
		_, _ = fmt.Fprintf(
			res, `{"ok":false,"error_code":%d,"description":%q,"parameters":{"retry_after":1}}`,
			r.code, r.description,
		)

		return
	}

	req.Body = io.NopCloser(strings.NewReader(string(data)))

	r.fakeTelegram.ServeHTTP(res, req)
}

func deskAlways(context.Context, int, string) bool { return true }

type fakeSession struct {
	mutex  sync.Mutex
	id     string
	pid    int
	events chan owned.Event
	closed sync.Once
	sent   []string
	stops  int
	order  []string

	titleErr error
	sendErr  error
	status   *owned.SettingLabels
}

func (s *fakeSession) ID() string {
	return s.id
}

func (s *fakeSession) ProcessID() int {
	return s.pid
}

func (s *fakeSession) SettingLabels() owned.SettingLabels {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.status == nil {
		return owned.SettingLabels{Model: "", Effort: "", Mode: ""}
	}

	return *s.status
}

func (s *fakeSession) Commands() []owned.Command {
	return nil
}

func (s *fakeSession) Events() <-chan owned.Event {
	return s.events
}

func (s *fakeSession) Send(text string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.sent = append(s.sent, text)
	s.order = append(s.order, "send: "+text)

	return s.sendErr
}

func (s *fakeSession) RequestTitle(text string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.order = append(s.order, "title: "+text)

	return s.titleErr
}

func (s *fakeSession) Interrupt() error {
	return nil
}

func (s *fakeSession) Stop() {
	s.mutex.Lock()
	s.stops++
	s.mutex.Unlock()

	s.closed.Do(func() { close(s.events) })
}

func (s *fakeSession) Allow(string) error {
	return nil
}

func (s *fakeSession) Refuse(string, string) error {
	return nil
}

func (s *fakeSession) ApprovePlan(string) (string, error) {
	return "", nil
}

func (s *fakeSession) RevisePlan(string, string) error {
	return nil
}

func (s *fakeSession) AnswerQuestion(string, [][]string) error {
	return nil
}

func (s *fakeSession) Setting(owned.Setting) (owned.SettingState, error) {
	return owned.SettingState{Current: "", ModelLabel: "", Choices: nil}, nil
}

func (s *fakeSession) Match(owned.Setting, string) (string, bool) {
	return "", false
}

func (s *fakeSession) Change(owned.Setting, string) (string, error) {
	return "", nil
}

func (s *fakeSession) ordered() []string {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return slices.Clone(s.order)
}

func (s *fakeSession) texts() []string {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return slices.Clone(s.sent)
}

func (s *fakeSession) stopped() int {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.stops
}

type continueCall struct {
	folder    string
	sessionID string
	prompted  bool
}

type fakeContinuer struct {
	mutex   sync.Mutex
	calls   []continueCall
	session *fakeSession
	err     error
}

func (c *fakeContinuer) start(
	_ context.Context, folder, sessionID string, prompted bool,
) startedSession {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.calls = append(c.calls, continueCall{folder: folder, sessionID: sessionID, prompted: prompted})

	if c.err != nil {
		return startedSession{session: nil, err: c.err}
	}

	return startedSession{session: c.session, err: nil}
}

func (c *fakeContinuer) started() []continueCall {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	return slices.Clone(c.calls)
}

var errNoSettingsFile = errors.New("no settings file")

type absentSettingsFiles struct{}

func (absentSettingsFiles) SettingsContent() (string, error) {
	return "", errNoSettingsFile
}

func (absentSettingsFiles) ChangeSetting(string, string) (store.SettingLine, error) {
	return store.SettingLine{Name: "", Value: ""}, errNoSettingsFile
}

type toolAnswer struct {
	id     string
	text   string
	failed bool
}

type fakeAssistant struct {
	mutex     sync.Mutex
	pid       int
	events    chan owned.Event
	closed    sync.Once
	sent      []string
	answers   []toolAnswer
	refused   []string
	stops     int
	sendFails bool
	model     string
}

func (a *fakeAssistant) ProcessID() int {
	return a.pid
}

func (a *fakeAssistant) Events() <-chan owned.Event {
	return a.events
}

func (a *fakeAssistant) Send(text string) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	if a.sendFails {
		return errNetwork
	}

	a.sent = append(a.sent, text)

	return nil
}

func (a *fakeAssistant) Stop() {
	a.mutex.Lock()
	a.stops++
	a.mutex.Unlock()

	a.closed.Do(func() { close(a.events) })
}

func (a *fakeAssistant) Refuse(requestID, _ string) error {
	a.refused = append(a.refused, requestID)

	return nil
}

func (a *fakeAssistant) AnswerTool(requestID, text string, failed bool) error {
	a.answers = append(a.answers, toolAnswer{id: requestID, text: text, failed: failed})

	return nil
}

func (a *fakeAssistant) Setting(owned.Setting) (owned.SettingState, error) {
	return owned.SettingState{
		Current: "Haiku 5.5", ModelLabel: "",
		Choices: []owned.Choice{{Key: sonnetModel, Label: "Sonnet", Line: "", Current: false}},
	}, nil
}

func (a *fakeAssistant) Match(_ owned.Setting, name string) (string, bool) {
	return name, name == sonnetModel
}

func (a *fakeAssistant) Change(_ owned.Setting, key string) (string, error) {
	a.model = key

	return key, nil
}

func (a *fakeAssistant) sentTexts() []string {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	return append([]string(nil), a.sent...)
}
