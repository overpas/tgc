package attached

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	quickWait  = 40 * time.Millisecond
	longWait   = time.Minute
	resultWait = 5 * time.Second
)

func TestNextHandsOutThePromptsOfOneSessionInOrderAndNeverToAnother(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: quickWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })

	_, _ = queues.next(t.Context(), t.Context(), "a")
	_, _ = queues.next(t.Context(), t.Context(), "b")

	errs := []error{
		queues.offer("a", "a1", func(PromptResult) {}),
		queues.offer("b", "b1", func(PromptResult) {}),
		queues.offer("a", "a2", func(PromptResult) {}),
	}

	firstA, foundFirstA := queues.next(t.Context(), t.Context(), "a")
	secondA, foundSecondA := queues.next(t.Context(), t.Context(), "a")
	onlyB, foundB := queues.next(t.Context(), t.Context(), "b")
	_, foundMoreA := queues.next(t.Context(), t.Context(), "a")
	_, foundMoreB := queues.next(t.Context(), t.Context(), "b")

	if errors.Join(errs...) != nil || !foundFirstA || !foundSecondA || !foundB {
		t.Fatalf("offers = %v, found = %v %v %v", errs, foundFirstA, foundSecondA, foundB)
	}

	if firstA.text != "a1" || secondA.text != "a2" || onlyB.text != "b1" {
		t.Fatalf("texts = %q %q %q", firstA.text, secondA.text, onlyB.text)
	}

	if foundMoreA || foundMoreB {
		t.Fatalf("more = %v %v, want none", foundMoreA, foundMoreB)
	}
}

func TestNextReturnsAPromptThatArrivesWhileItWaits(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: resultWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	answers := make(chan string, 1)

	go func() {
		prompt, found := queues.next(t.Context(), t.Context(), "a")
		if found {
			answers <- prompt.text
		} else {
			answers <- ""
		}
	}()

	var offerErr error

	for range 500 {
		offerErr = queues.offer("a", "hello", func(PromptResult) {})
		if offerErr == nil {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	select {
	case got := <-answers:
		if offerErr != nil || got != "hello" {
			t.Fatalf("offer = %v, got %q", offerErr, got)
		}
	case <-time.After(resultWait):
		t.Fatal("the waiting request did not return")
	}
}

func TestOfferRefusesASessionWhoseAddOnIsGone(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: time.Millisecond, presence: 10 * quickWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })

	neverAsked := queues.offer("unknown", "x", func(PromptResult) {})

	_, _ = queues.next(t.Context(), t.Context(), "a")

	justAsked := queues.offer("a", "x", func(PromptResult) {})

	var askedLongAgo error

	for range 1000 {
		askedLongAgo = queues.offer("a", "x", func(PromptResult) {})
		if askedLongAgo != nil {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	if !errors.Is(neverAsked, errNoAddOn) || justAsked != nil || !errors.Is(askedLongAgo, errNoAddOn) {
		t.Fatalf("errors = %v, %v, %v", neverAsked, justAsked, askedLongAgo)
	}
}

func TestOfferReportsFailureForAPromptThatNobodyTakes(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: time.Millisecond, presence: longWait, takeWait: quickWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	results := make(chan PromptResult, 1)

	_, _ = queues.next(t.Context(), t.Context(), "a")

	err := queues.offer("a", "x", func(result PromptResult) { results <- result })

	select {
	case got := <-results:
		if err != nil || got != PromptFailed {
			t.Fatalf("offer = %v, result = %v, want failed", err, got)
		}
	case <-time.After(resultWait):
		t.Fatal("no result for a prompt that nobody took")
	}
}

func TestAPromptBehindATakenOneDoesNotExpireWhileTheTakenOneWaitsToEnter(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: time.Millisecond, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	results := make(chan PromptResult, 2)

	_, _ = queues.next(t.Context(), t.Context(), "a")

	errs := errors.Join(
		queues.offer("a", "one", func(result PromptResult) { results <- result }),
		queues.offer("a", "two", func(result PromptResult) { results <- result }),
	)

	one, _ := queues.next(t.Context(), t.Context(), "a")

	queues.mutex.Lock()
	behindArmed := len(queues.lanes["a"].pending) == 1 && queues.lanes["a"].pending[0].timer != nil
	queues.mutex.Unlock()

	queues.finish("a", one.id, CommandResult{
		Entered: true, Refusal: "", Text: "", SessionID: "", Key: "", Fresh: false, unknown: false,
	})

	two, foundTwo := queues.next(t.Context(), t.Context(), "a")

	first := <-results

	var second PromptResult

	select {
	case second = <-results:
	default:
		second = PromptEntered
	}

	if errs != nil || behindArmed || !foundTwo || two.text != "two" || first != PromptEntered ||
		second == PromptFailed {
		t.Fatalf(
			"errors = %v, armed = %v, found = %v, results = %v %v, want the second handed out unarmed",
			errs, behindArmed, foundTwo, first, second,
		)
	}
}

func TestATakenPromptOfARunningSessionIsNotFailedWhileItWaitsToEnter(t *testing.T) {
	t.Parallel()

	var alive atomic.Bool

	alive.Store(true)

	checked := make(chan struct{}, 16)

	queues := newPromptQueues(promptTiming{
		pollWait: time.Millisecond, presence: longWait, takeWait: longWait, liveCheck: quickWait,
	}, func(context.Context, string) bool {
		select {
		case checked <- struct{}{}:
		default:
		}

		return alive.Load()
	})

	results := make(chan PromptResult, 1)

	_, _ = queues.next(t.Context(), t.Context(), "a")

	err := queues.offer("a", "x", func(result PromptResult) { results <- result })
	taken, found := queues.next(t.Context(), t.Context(), "a")

	for range 2 {
		select {
		case <-checked:
		case <-time.After(resultWait):
			t.Fatal("the session was not checked again after a true answer")
		}
	}

	var early PromptResult

	waited := true

	select {
	case early = <-results:
		waited = false
	default:
	}

	alive.Store(false)

	var late PromptResult

	select {
	case late = <-results:
	case <-time.After(resultWait):
		t.Fatal("no result after the session ended")
	}

	if err != nil || !found || taken.text != "x" || !waited || late != PromptFailed {
		t.Fatalf("error = %v, found = %v, waited = %v (%v), late = %v", err, found, waited, early, late)
	}
}

func TestANewRequestOfASessionEndsTheEarlierWaitingOneAndGetsTheNextPrompt(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: resultWait, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	earlier := make(chan bool, 1)

	go func() {
		_, found := queues.next(t.Context(), t.Context(), "a")
		earlier <- found
	}()

	var offerErr error

	for range 500 {
		queues.mutex.Lock()
		waiting := queues.lanes["a"] != nil && queues.lanes["a"].waiting > 0
		queues.mutex.Unlock()

		if waiting {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	later := make(chan string, 1)

	go func() {
		prompt, found := queues.next(t.Context(), t.Context(), "a")
		if found {
			later <- prompt.text
		} else {
			later <- ""
		}
	}()

	select {
	case found := <-earlier:
		if found {
			t.Fatal("the earlier request took a prompt, want it ended empty")
		}
	case <-time.After(resultWait):
		t.Fatal("the earlier request still waits after a new request of the same session")
	}

	for range 500 {
		offerErr = queues.offer("a", "hello", func(PromptResult) {})
		if offerErr == nil {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	select {
	case got := <-later:
		if got != "hello" {
			t.Fatalf("later request got %q, want hello", got)
		}
	case <-time.After(resultWait):
		t.Fatal("the later request got no prompt")
	}
}

func TestReportPassesTheSubmitResultToTheCaller(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: time.Millisecond, presence: longWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	results := make(chan PromptResult, 2)

	_, _ = queues.next(t.Context(), t.Context(), "a")

	errs := errors.Join(
		queues.offer("a", "one", func(result PromptResult) { results <- result }),
		queues.offer("a", "two", func(result PromptResult) { results <- result }),
	)

	one, _ := queues.next(t.Context(), t.Context(), "a")
	two, _ := queues.next(t.Context(), t.Context(), "a")

	queues.finish("a", one.id, CommandResult{
		Entered: true, Refusal: "", Text: "", SessionID: "", Key: "", Fresh: false, unknown: false,
	})
	queues.finish("a", two.id, CommandResult{
		Entered: false, Refusal: "", Text: "", SessionID: "", Key: "", Fresh: false, unknown: false,
	})

	entered := <-results
	failed := <-results

	if errs != nil || entered != PromptEntered || failed != PromptFailed {
		t.Fatalf("errors = %v, results = %v %v", errs, entered, failed)
	}
}

func TestOfferKeepsAnAddOnWithATakenPromptPresent(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: time.Millisecond, presence: quickWait, takeWait: longWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })

	_, _ = queues.next(t.Context(), t.Context(), "a")
	_ = queues.offer("a", "running", func(PromptResult) {})
	_, _ = queues.next(t.Context(), t.Context(), "a")

	for range 1000 {
		queues.mutex.Lock()
		expired := time.Since(queues.lanes["a"].seen) >= queues.timing.presence
		queues.mutex.Unlock()

		if expired {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	err := queues.offer("a", "behind it", func(PromptResult) {})
	if err != nil {
		t.Fatalf("offer = %v, want nil while the first prompt waits to enter", err)
	}
}

func TestServeRequestsProtectsTheSocketAndItsFolder(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "prm"+rand.Text()[:8])
	path := filepath.Join(base, "tgc", "prompt.sock")

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	server, serveErr := New(t.TempDir()).ServeRequests(t.Context(), path, noFiles, func(Event) {})
	if serveErr != nil {
		t.Fatal(serveErr)
	}

	t.Cleanup(func() { _ = server.Close() })

	folder, folderErr := os.Stat(filepath.Dir(path))
	socket, socketErr := os.Stat(path)

	if folderErr != nil || socketErr != nil {
		t.Fatalf("stat = %v, %v", folderErr, socketErr)
	}

	if folder.Mode().Perm() != 0o700 || socket.Mode().Perm() != 0o600 {
		t.Fatalf("modes = %v and %v, want 0700 and 0600", folder.Mode().Perm(), socket.Mode().Perm())
	}
}

func TestServeRequestsCarriesAPromptFromTheDeskKeyToTheAddOnAndBack(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	base := filepath.Join("/tmp", "prm"+rand.Text()[:8])
	path := filepath.Join(base, "prompt.sock")
	record := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"sessionId":"s1","hostSessionId":"local_x"}`

	root, err := os.OpenRoot(home)
	if err == nil {
		err = root.MkdirAll(".claude/sessions", 0o750)
	}

	if err == nil {
		err = root.WriteFile(".claude/sessions/"+strconv.Itoa(os.Getpid())+".json", []byte(record), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	driver := New(home)

	server, serveErr := driver.ServeRequests(t.Context(), path, noFiles, func(Event) {})
	if serveErr != nil {
		t.Fatal(serveErr)
	}

	t.Cleanup(func() { _ = server.Close() })

	transport := new(http.Transport)
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer

		return dialer.DialContext(ctx, "unix", path)
	}

	client := new(http.Client)
	client.Transport = transport

	type answer struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}

	answers := make(chan answer, 1)

	go func() {
		request, _ := http.NewRequestWithContext(
			t.Context(), http.MethodPost, "http://tgc/next", bytes.NewReader([]byte(`{"session":"s1"}`)),
		)

		response, doErr := client.Do(request)
		if doErr != nil {
			answers <- answer{ID: "", Text: doErr.Error()}

			return
		}

		defer func() { _ = response.Body.Close() }()

		var got answer

		_ = json.NewDecoder(response.Body).Decode(&got)

		answers <- got
	}()

	results := make(chan PromptResult, 1)

	var offerErr error

	for range 500 {
		offerErr = driver.Offer(
			t.Context(), "local_x", "fix it", func(result PromptResult) { results <- result },
		)
		if offerErr == nil {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	var got answer

	select {
	case got = <-answers:
	case <-time.After(resultWait):
		t.Fatal("the request got no prompt")
	}

	report, _ := http.NewRequestWithContext(
		t.Context(), http.MethodPost, "http://tgc/result",
		bytes.NewReader([]byte(`{"session":"s1","id":"`+got.ID+`","entered":true}`)),
	)

	response, reportErr := client.Do(report)
	if reportErr == nil {
		_ = response.Body.Close()
	}

	elsewhere := driver.Offer(t.Context(), "local_other", "x", func(PromptResult) {})

	select {
	case result := <-results:
		if offerErr != nil || reportErr != nil || got.Text != "fix it" || result != PromptEntered {
			t.Fatalf("offer = %v, report = %v, got = %+v, result = %v", offerErr, reportErr, got, result)
		}
	case <-time.After(resultWait):
		t.Fatal("the caller got no result")
	}

	if !errors.Is(elsewhere, errSessionGone) {
		t.Fatalf("other key = %v, want a gone session", elsewhere)
	}
}

func TestATakenPromptWhoseRequesterIsGoneFailsAfterANewRequestArrives(t *testing.T) {
	t.Parallel()

	queues := newPromptQueues(promptTiming{
		pollWait: time.Millisecond, presence: longWait, takeWait: quickWait, liveCheck: longWait,
	}, func(context.Context, string) bool { return false })
	results := make(chan PromptResult, 1)

	_, _ = queues.next(t.Context(), t.Context(), "a")

	err := queues.offer("a", "x", func(result PromptResult) { results <- result })
	taken, found := queues.next(t.Context(), t.Context(), "a")

	queues.mutex.Lock()
	armed := taken.stale
	queues.mutex.Unlock()

	if armed {
		t.Fatal("the take wait of the taken prompt started before a new request arrived")
	}

	_, _ = queues.next(t.Context(), t.Context(), "a")

	select {
	case got := <-results:
		if err != nil || !found || taken.text != "x" || got != PromptFailed {
			t.Fatalf("offer = %v, found = %v, result = %v, want failed", err, found, got)
		}
	case <-time.After(resultWait):
		t.Fatal("a taken prompt of a gone requester stayed taken")
	}
}

func TestServeRequestsPassesASendFileRequestToTheLoopAndItsAnswerBack(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "snd"+rand.Text()[:8])
	path := filepath.Join(base, "prompt.sock")

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	driver := New(t.TempDir())
	seen := make(chan FileRequest, 1)

	server, serveErr := driver.ServeRequests(t.Context(), path, func(request FileRequest) {
		seen <- request

		request.Reply("Sent chart.png to the Telegram topic.")
	}, func(Event) {})
	if serveErr != nil {
		t.Fatal(serveErr)
	}

	t.Cleanup(func() { _ = server.Close() })

	transport := new(http.Transport)
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer

		return dialer.DialContext(ctx, "unix", path)
	}

	client := new(http.Client)
	client.Transport = transport

	post := func(body string) (int, string) {
		request, _ := http.NewRequestWithContext(
			t.Context(), http.MethodPost, "http://tgc/send-file", strings.NewReader(body),
		)

		response, doErr := client.Do(request)
		if doErr != nil {
			t.Fatal(doErr)
		}

		defer func() { _ = response.Body.Close() }()

		data, _ := io.ReadAll(response.Body)

		return response.StatusCode, string(data)
	}

	badStatus, _ := post(`{"session":"s1"}`)
	status, answer := post(`{"session":"s1","path":"out/chart.png","caption":"Chart","asFile":true}`)

	got := <-seen

	if badStatus != http.StatusBadRequest || status != http.StatusOK ||
		strings.TrimSpace(answer) != `{"text":"Sent chart.png to the Telegram topic."}` {
		t.Fatalf("statuses %d and %d, answer %q", badStatus, status, answer)
	}

	if got.SessionID != "s1" || got.Path != "out/chart.png" || got.Caption != "Chart" || !got.AsFile {
		t.Fatalf("request = %+v", got)
	}
}

func noFiles(FileRequest) {}
