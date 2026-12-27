package bot

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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
		formatted: true, silent: true, replyTo: 0, rows: nil,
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
		formatted: true, silent: false, replyTo: 0, rows: nil,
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
		formatted: false, silent: false, replyTo: 0, rows: nil,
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
		replyTo: 0, rows: nil,
	})

	var waiting *tooManyError

	if !errors.As(err, &waiting) || waiting.wait != 4*time.Second {
		t.Fatalf("deliver() error = %v, want a wait of 4s", err)
	}
}

func TestProbeTopicRepliesToAMissingMessageAndReadsEachAnswer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		answer string
		want   error
	}{
		{
			"live topic", http.StatusBadRequest,
			`{"ok":false,"error_code":400,"description":"Bad Request: message to be replied not found"}`,
			nil,
		},
		{
			"gone topic", http.StatusBadRequest,
			`{"ok":false,"error_code":400,"description":"Bad Request: message thread not found"}`,
			ErrTopicGone,
		},
		{"posted probe", http.StatusOK, `{"ok":true,"result":{"message_id":7}}`, ErrProbePosted},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
				_, _ = io.Copy(io.Discard, req.Body)

				res.WriteHeader(test.status)
				_, _ = io.WriteString(res, test.answer)
			}))
			defer server.Close()

			client := New(server.URL, "123:tok", 7, nil)

			got := client.probeTopic(t.Context(), -1001, 5)

			if test.want == nil && got != nil || test.want != nil && !errors.Is(got, test.want) {
				t.Fatalf("probeTopic() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestProbeTopicRepliesSilentlyToAMissingMessageOfTheTopic(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var body map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		mutex.Lock()
		_ = json.Unmarshal(data, &body)
		mutex.Unlock()

		res.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(res, `{"ok":false,"error_code":400,`+
			`"description":"Bad Request: message to be replied not found"}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	_ = client.probeTopic(t.Context(), -1001, 5)

	mutex.Lock()
	defer mutex.Unlock()

	reply, _ := body["reply_parameters"].(map[string]any)

	if reply["message_id"] != float64(probeReplyID) || reply["allow_sending_without_reply"] != false ||
		body["disable_notification"] != true || body["message_thread_id"] != float64(5) {
		t.Fatalf("probe body = %v", body)
	}
}

func TestReopenAndRenameTopicCallTheirMethodsAndAcceptANotModifiedAnswer(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var paths []string

	var bodies []map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		var body map[string]any

		_ = json.Unmarshal(data, &body)

		mutex.Lock()

		paths = append(paths, req.URL.Path)
		bodies = append(bodies, body)
		mutex.Unlock()

		res.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(res, `{"ok":false,"error_code":400,`+
			`"description":"Bad Request: TOPIC_NOT_MODIFIED"}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	reopenErr := client.reopenTopic(t.Context(), -1001, 5)
	renameErr := client.renameTopic(t.Context(), -1001, 5, "Desk work")

	mutex.Lock()
	defer mutex.Unlock()

	if reopenErr != nil || renameErr != nil || len(paths) != 2 ||
		paths[0] != "/bot123:tok/reopenForumTopic" || paths[1] != "/bot123:tok/editForumTopic" ||
		bodies[1]["name"] != "Desk work" || bodies[1]["message_thread_id"] != float64(5) {
		t.Fatalf("calls = %v, %v, %v, %v", paths, bodies, reopenErr, renameErr)
	}
}

func TestReactSendsTheEmojiToSetAndAnEmptyListToClear(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var paths []string

	var bodies []map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		var body map[string]any

		_ = json.Unmarshal(data, &body)

		mutex.Lock()

		paths = append(paths, req.URL.Path)
		bodies = append(bodies, body)
		mutex.Unlock()

		_, _ = io.WriteString(res, `{"ok":true,"result":true}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	setErr := client.react(t.Context(), -1001, 55, "👀")
	clearErr := client.react(t.Context(), -1001, 55, "")

	mutex.Lock()
	defer mutex.Unlock()

	if setErr != nil || clearErr != nil || len(paths) != 2 ||
		paths[0] != "/bot123:tok/setMessageReaction" || paths[1] != "/bot123:tok/setMessageReaction" {
		t.Fatalf("calls = %v, %v, %v", paths, setErr, clearErr)
	}

	wantSet := map[string]any{
		keyChatID: float64(-1001), keyMessageID: float64(55),
		"reaction": []any{map[string]any{"type": "emoji", "emoji": "👀"}},
	}
	wantCleared := map[string]any{
		keyChatID: float64(-1001), keyMessageID: float64(55), "reaction": []any{},
	}

	if !reflect.DeepEqual(bodies[0], wantSet) || !reflect.DeepEqual(bodies[1], wantCleared) {
		t.Fatalf("bodies = %v and %v, want %v and %v", bodies[0], bodies[1], wantSet, wantCleared)
	}
}

func TestCreateTopicForTheQueueReturnsATelegramWaitInsteadOfWaitingForIt(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		mutex.Lock()

		calls++
		mutex.Unlock()

		res.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(res, `{"ok":false,"error_code":429,`+
			`"description":"Too Many Requests: retry after 35","parameters":{"retry_after":35}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	_, err := client.createTopic(t.Context(), -1001, "Desk work")

	mutex.Lock()
	defer mutex.Unlock()

	waiting, limited := errors.AsType[*tooManyError](err)

	if !limited || waiting.wait != 35*time.Second || calls != 1 {
		t.Fatalf("createTopic() = %v after %d calls, want a wait of 35s after one call", err, calls)
	}
}

func TestDeliverSendsTheReplyParametersOfAReply(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var body map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		mutex.Lock()
		defer mutex.Unlock()

		_ = json.Unmarshal(data, &body)

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":8}}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	_, err := client.deliver(t.Context(), delivery{
		chatID: -1001, threadID: 5, messageID: 0, text: waitsText, formatted: false, silent: true,
		replyTo: 777, rows: nil,
	})

	mutex.Lock()
	defer mutex.Unlock()

	reply, _ := body["reply_parameters"].(map[string]any)

	if err != nil || reply["message_id"] != float64(777) || body["disable_notification"] != true {
		t.Fatalf("deliver() = %v with body %v", err, body)
	}
}

func TestUploadSendsAMultipartPhotoWithAThreadAndACaptionCutToTheLimit(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var (
		path    string
		fields  = map[string]string{}
		content string
	)

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		reader, readerErr := req.MultipartReader()

		mutex.Lock()
		defer mutex.Unlock()

		path = req.URL.Path

		for readerErr == nil {
			part, partErr := reader.NextPart()
			if partErr != nil {
				break
			}

			data, _ := io.ReadAll(part)

			if part.FileName() != "" {
				content = part.FileName() + ":" + string(data)
			} else {
				fields[part.FormName()] = string(data)
			}
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":31}}`)
	}))
	defer server.Close()

	file := filepath.Join(t.TempDir(), "chart.png")

	writeErr := os.WriteFile(file, []byte("png bytes"), 0o600)

	messageID, err := New(server.URL, "123:tok", 7, nil).upload(
		t.Context(), -1001, 5,
		outgoingFile{path: file, caption: strings.Repeat("é", 1100), kind: filePhoto},
	)

	mutex.Lock()
	defer mutex.Unlock()

	if writeErr != nil || err != nil || messageID != 31 {
		t.Fatalf("upload() = %d, %v (write %v)", messageID, err, writeErr)
	}

	if path != "/bot123:tok/sendPhoto" || fields["chat_id"] != "-1001" ||
		fields["message_thread_id"] != "5" || len([]rune(fields["caption"])) != 1024 ||
		content != "chart.png:png bytes" {
		t.Fatalf("path %q, fields %v, content %q", path, fields, content)
	}
}

func TestUploadSendsADocumentAgainWhenTelegramRefusesThePhoto(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	var paths []string

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()

		paths = append(paths, req.URL.Path)

		if strings.HasSuffix(req.URL.Path, "/sendPhoto") {
			res.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(res,
				`{"ok":false,"error_code":400,"description":"Bad Request: PHOTO_INVALID_DIMENSIONS"}`)

			return
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":32}}`)
	}))
	defer server.Close()

	file := filepath.Join(t.TempDir(), "wide.png")

	writeErr := os.WriteFile(file, []byte("png bytes"), 0o600)

	messageID, err := New(server.URL, "123:tok", 7, nil).upload(
		t.Context(), -1001, 0, outgoingFile{path: file, caption: "", kind: filePhoto},
	)

	mutex.Lock()
	defer mutex.Unlock()

	if writeErr != nil || err != nil || messageID != 32 || len(paths) != 2 ||
		paths[1] != "/bot123:tok/sendDocument" {
		t.Fatalf("upload() = %d, %v after %v (write %v)", messageID, err, paths, writeErr)
	}
}

func TestUploadCutsTheCaptionByUTF16UnitsNotByCharacters(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	caption := ""

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		reader, readerErr := req.MultipartReader()

		mutex.Lock()
		defer mutex.Unlock()

		for readerErr == nil {
			part, partErr := reader.NextPart()
			if partErr != nil {
				break
			}

			data, _ := io.ReadAll(part)

			if part.FormName() == "caption" {
				caption = string(data)
			}
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":33}}`)
	}))
	defer server.Close()

	file := filepath.Join(t.TempDir(), "log.txt")

	writeErr := os.WriteFile(file, []byte("log"), 0o600)

	_, err := New(server.URL, "123:tok", 7, nil).upload(
		t.Context(), -1001, 0,
		outgoingFile{path: file, caption: strings.Repeat("😀", 600), kind: fileDocument},
	)

	mutex.Lock()
	defer mutex.Unlock()

	if writeErr != nil || err != nil || utf16Units(caption) != 1024 {
		t.Fatalf("upload() = %v (write %v), caption of %d units, want 1024",
			err, writeErr, utf16Units(caption))
	}
}

func TestUploadSendsAVoiceMessageWithItsCaption(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	path, content := "", ""
	fields := map[string]string{}

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		reader, readerErr := req.MultipartReader()

		mutex.Lock()
		defer mutex.Unlock()

		path = req.URL.Path

		for readerErr == nil {
			part, partErr := reader.NextPart()
			if partErr != nil {
				break
			}

			data, _ := io.ReadAll(part)

			if part.FileName() != "" {
				content = part.FormName() + ":" + part.FileName() + ":" + string(data)
			} else {
				fields[part.FormName()] = string(data)
			}
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":{"message_id":34}}`)
	}))
	defer server.Close()

	file := filepath.Join(t.TempDir(), "voice.ogg")

	writeErr := os.WriteFile(file, []byte("opus"), 0o600)

	messageID, err := New(server.URL, "123:tok", 7, nil).upload(
		t.Context(), -1001, 5,
		outgoingFile{path: file, caption: "The rest is in the text.", kind: fileVoice},
	)

	mutex.Lock()
	defer mutex.Unlock()

	if writeErr != nil || err != nil || messageID != 34 || path != "/bot123:tok/sendVoice" ||
		content != "voice:voice.ogg:opus" || fields["message_thread_id"] != "5" ||
		fields["caption"] != "The rest is in the text." {
		t.Fatalf("upload() = %d, %v to %q, %v, %q", messageID, err, path, fields, content)
	}
}

func TestClearButtonsSendsAnEmptyKeyboardAndAcceptsAMessageThatNeedsNoChange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		answer string
		fails  bool
	}{
		{"removed", `{"ok":true,"result":true}`, false},
		{
			"not modified",
			`{"ok":false,"error_code":400,"description":"Bad Request: message is not modified"}`, false,
		},
		{
			"message gone",
			`{"ok":false,"error_code":400,"description":"Bad Request: message to edit not found"}`, false,
		},
		{
			"another refusal",
			`{"ok":false,"error_code":400,"description":"Bad Request: not enough rights"}`, true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var mutex sync.Mutex

			var path, body string

			server := httptest.NewServer(http.HandlerFunc(
				func(res http.ResponseWriter, req *http.Request) {
					data, _ := io.ReadAll(req.Body)

					mutex.Lock()
					defer mutex.Unlock()

					path, body = req.URL.Path, string(data)

					_, _ = io.WriteString(res, test.answer)
				}))
			defer server.Close()

			err := New(server.URL, "123:tok", 7, nil).clearButtons(t.Context(), -1001, 9)

			mutex.Lock()
			defer mutex.Unlock()

			want := `{"chat_id":-1001,"message_id":9,"reply_markup":{"inline_keyboard":[]}}`
			if (err != nil) != test.fails || path != "/bot123:tok/editMessageReplyMarkup" ||
				body != want {
				t.Fatalf("clearButtons() = %v, call %s %s", err, path, body)
			}
		})
	}
}

func TestPinIsSilentAndADeletionOfAGoneMessageSucceeds(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	bodies := map[string]map[string]any{}

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)

		var body map[string]any

		_ = json.Unmarshal(data, &body)

		method := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]

		mutex.Lock()
		defer mutex.Unlock()

		bodies[method] = body

		if method == "deleteMessage" {
			res.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(res, `{"ok":false,"error_code":400,`+
				`"description":"Bad Request: message to delete not found"}`)

			return
		}

		_, _ = io.WriteString(res, `{"ok":true,"result":true}`)
	}))
	defer server.Close()

	client := New(server.URL, "123:tok", 7, nil)

	pinErr := client.pin(t.Context(), -1001, 8)
	deleteErr := client.deleteMessage(t.Context(), -1001, 9)

	mutex.Lock()
	defer mutex.Unlock()

	wantPin := map[string]any{
		keyChatID: float64(-1001), keyMessageID: float64(8), "disable_notification": true,
	}
	wantDelete := map[string]any{keyChatID: float64(-1001), keyMessageID: float64(9)}

	if pinErr != nil || deleteErr != nil || !reflect.DeepEqual(bodies["pinChatMessage"], wantPin) ||
		!reflect.DeepEqual(bodies["deleteMessage"], wantDelete) {
		t.Fatalf("pin = %v, delete = %v, bodies = %v", pinErr, deleteErr, bodies)
	}
}
