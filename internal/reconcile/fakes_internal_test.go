package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/overpas/tgc/internal/provision"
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

type fakeTelegram struct {
	server      *httptest.Server
	mutex       sync.Mutex
	calls       []telegramCall
	nextMessage int64
	nextThread  int64
}

func (f *fakeTelegram) ServeHTTP(res http.ResponseWriter, req *http.Request) {
	data, _ := io.ReadAll(req.Body)

	var params map[string]any

	_ = json.Unmarshal(data, &params)

	method := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]

	f.mutex.Lock()
	f.calls = append(f.calls, telegramCall{method: method, params: params})

	var result any = true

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
