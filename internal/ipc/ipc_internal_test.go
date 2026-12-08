package ipc

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const textAnswer = "answer"

func TestListenProtectsTheSocketAndItsFolder(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	path := filepath.Join(base, "tgc", "hook.sock")

	server, listenErr := Listen(t.Context(), path)
	if listenErr != nil {
		t.Fatal(listenErr)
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

func TestListenReplacesAStaleSocketFile(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	path := filepath.Join(base, "hook.sock")

	err = os.WriteFile(path, []byte("old"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	server, listenErr := Listen(t.Context(), path)
	if listenErr != nil {
		t.Fatalf("Listen() = %v, want the stale file replaced", listenErr)
	}

	_ = server.Close()
}

func TestListenRefusesAPathOverTheLimit(t *testing.T) {
	t.Parallel()

	path := "/tmp/" + string(bytes.Repeat([]byte("a"), maxPath)) + "/hook.sock"

	_, err := Listen(t.Context(), path)

	if !errors.Is(err, ErrPathTooLong) {
		t.Fatalf("Listen() = %v, want ErrPathTooLong", err)
	}
}

func TestEventsOneAfterAnotherReachTheHandlerInOrder(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	path := filepath.Join(base, "hook.sock")

	server, listenErr := Listen(t.Context(), path)
	if listenErr != nil {
		t.Fatal(listenErr)
	}

	var (
		mutex sync.Mutex
		got   []string
		done  sync.WaitGroup
	)

	done.Go(func() {
		server.Serve(func(data []byte) {
			mutex.Lock()
			defer mutex.Unlock()

			got = append(got, string(data))
		}, func([]byte) bool { return false }, func(error) {})
	})

	const count = 50

	want := make([]string, 0, count)

	for index := range count {
		event := "event " + strconv.Itoa(index)
		want = append(want, event)

		sendErr := Send(context.Background(), path, []byte(event), time.Second)
		if sendErr != nil {
			t.Fatal(sendErr)
		}
	}

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		mutex.Lock()
		reached := len(got)
		mutex.Unlock()

		if reached == count {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	_ = server.Close()

	done.Wait()

	mutex.Lock()
	defer mutex.Unlock()

	if len(got) != count {
		t.Fatalf("handled %d events, want %d", len(got), count)
	}

	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("event %d = %q, want %q", index, got[index], want[index])
		}
	}
}

func TestAnEventOverTheLimitIsDroppedAndTheServerContinues(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	path := filepath.Join(base, "hook.sock")

	server, listenErr := Listen(t.Context(), path)
	if listenErr != nil {
		t.Fatal(listenErr)
	}

	received := make(chan string, 4)

	var done sync.WaitGroup

	done.Go(func() {
		server.Serve(
			func(data []byte) { received <- string(data[:min(len(data), 5)]) },
			func([]byte) bool { return false }, func(error) {},
		)
	})

	huge := bytes.Repeat([]byte("x"), MaxEvent+100)

	_ = Send(context.Background(), path, huge, time.Second)
	sendErr := Send(context.Background(), path, []byte("small"), time.Second)

	select {
	case first := <-received:
		if first != "small" {
			t.Fatalf("first handled event = %q, want the small one", first)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server handled nothing after the oversize event")
	}

	_ = server.Close()

	done.Wait()

	if sendErr != nil {
		t.Fatalf("Send() = %v", sendErr)
	}
}

func TestSendReturnsAtOnceWhenNothingListens(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	started := time.Now()

	missing := Send(context.Background(), filepath.Join(base, "none.sock"), []byte("x"), time.Second)

	stale := filepath.Join(base, "stale.sock")

	var config net.ListenConfig

	listener, listenErr := config.Listen(t.Context(), "unix", stale)
	if listenErr != nil {
		t.Fatal(listenErr)
	}

	unix, _ := listener.(*net.UnixListener)
	unix.SetUnlinkOnClose(false)

	_ = listener.Close()

	refused := Send(context.Background(), stale, []byte("x"), time.Second)

	if missing != nil || refused != nil || time.Since(started) > 500*time.Millisecond {
		t.Fatalf("Send() = %v, %v after %v, want no error at once", missing, refused, time.Since(started))
	}
}

func TestSendEndsWithinItsDeadlineWhenTheServerDoesNotRead(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	path := filepath.Join(base, "hook.sock")

	var config net.ListenConfig

	listener, listenErr := config.Listen(t.Context(), "unix", path)
	if listenErr != nil {
		t.Fatal(listenErr)
	}

	t.Cleanup(func() { _ = listener.Close() })

	accepted := make(chan net.Conn, 1)

	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			accepted <- conn
		}
	}()

	started := time.Now()

	sendErr := Send(context.Background(), path, bytes.Repeat([]byte("x"), 8<<20), 200*time.Millisecond)

	elapsed := time.Since(started)

	select {
	case conn := <-accepted:
		_ = conn.Close()
	default:
	}

	if sendErr == nil || elapsed > 2*time.Second {
		t.Fatalf("Send() = %v after %v, want a timeout within the deadline", sendErr, elapsed)
	}
}

func TestASlowConsumerDoesNotHoldTheSocket(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	path := filepath.Join(base, "hook.sock")

	server, listenErr := Listen(t.Context(), path)
	if listenErr != nil {
		t.Fatal(listenErr)
	}

	const (
		count = 8
		size  = 256 << 10
	)

	sizes := make(chan int, count)

	var done sync.WaitGroup

	done.Go(func() {
		server.Serve(func(data []byte) {
			time.Sleep(300 * time.Millisecond)

			sizes <- len(data)
		}, func([]byte) bool { return false }, func(error) {})
	})

	payload := bytes.Repeat([]byte("x"), size)
	started := time.Now()

	for range count {
		sendErr := Send(context.Background(), path, payload, 500*time.Millisecond)
		if sendErr != nil {
			t.Fatalf("Send() = %v, want the payload to reach the socket", sendErr)
		}
	}

	if time.Since(started) > 2*time.Second {
		t.Fatalf("the sends took %v, want them not to wait for the consumer", time.Since(started))
	}

	for range count {
		select {
		case got := <-sizes:
			if got != size {
				t.Fatalf("payload of %d bytes, want %d", got, size)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("a payload did not reach the consumer")
		}
	}

	_ = server.Close()

	done.Wait()
}

func TestAFullQueueDropsOnlyDiscardableEventsAndKeepsTheAnswer(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	path := filepath.Join(base, "hook.sock")

	server, listenErr := Listen(t.Context(), path)
	if listenErr != nil {
		t.Fatal(listenErr)
	}

	var (
		mutex    sync.Mutex
		got      []string
		done     sync.WaitGroup
		gate     = make(chan struct{})
		started  = make(chan struct{}, 1)
		reported = make(chan error, 1)
	)

	done.Go(func() {
		server.Serve(func(data []byte) {
			select {
			case started <- struct{}{}:
			default:
			}

			<-gate

			mutex.Lock()
			defer mutex.Unlock()

			got = append(got, string(data))
		}, func(data []byte) bool {
			return strings.HasPrefix(string(data), "delta")
		}, func(reason error) { reported <- reason })
	})

	send := func(event string) {
		var dialer net.Dialer

		deadline := time.Now().Add(10 * time.Second)

		for time.Now().Before(deadline) {
			conn, dialErr := dialer.DialContext(t.Context(), "unix", path)
			if dialErr != nil {
				time.Sleep(time.Millisecond)

				continue
			}

			_, writeErr := conn.Write([]byte(event))
			_ = conn.Close()

			if writeErr != nil {
				t.Fatal(writeErr)
			}

			return
		}

		t.Fatalf("the event %q was not accepted by the socket", event)
	}

	send("first")
	<-started

	for index := range queueSize {
		send("delta " + strconv.Itoa(index))
	}

	send("delta over")

	select {
	case reason := <-reported:
		if !errors.Is(reason, errQueueFull) {
			t.Fatalf("report = %v, want the full queue", reason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the drop of a full queue was not reported")
	}

	send(textAnswer)
	close(gate)

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		mutex.Lock()
		last := ""

		if len(got) > 0 {
			last = got[len(got)-1]
		}

		mutex.Unlock()

		if last == textAnswer {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	_ = server.Close()

	done.Wait()

	mutex.Lock()
	defer mutex.Unlock()

	if len(got) != queueSize+2 || got[len(got)-1] != textAnswer || slices.Contains(got, "delta over") {
		t.Fatalf("handled %d events, last %q, want the answer kept and the extra delta dropped",
			len(got), got[len(got)-1])
	}
}

func TestAFullQueueOfImportantEventsStillAcceptsLaterEvents(t *testing.T) {
	t.Parallel()

	base := filepath.Join("/tmp", "ipc"+rand.Text()[:8])

	err := os.Mkdir(base, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(base) })

	path := filepath.Join(base, "hook.sock")

	server, listenErr := Listen(t.Context(), path)
	if listenErr != nil {
		t.Fatal(listenErr)
	}

	var (
		mutex   sync.Mutex
		got     []string
		done    sync.WaitGroup
		gate    = make(chan struct{})
		started = make(chan struct{}, 1)
	)

	done.Go(func() {
		server.Serve(func(data []byte) {
			select {
			case started <- struct{}{}:
			default:
			}

			<-gate

			mutex.Lock()
			defer mutex.Unlock()

			got = append(got, string(data))
		}, func(data []byte) bool {
			return strings.HasPrefix(string(data), "delta")
		}, func(error) {})
	})

	send := func(event string) {
		var dialer net.Dialer

		deadline := time.Now().Add(10 * time.Second)

		for time.Now().Before(deadline) {
			conn, dialErr := dialer.DialContext(t.Context(), "unix", path)
			if dialErr != nil {
				time.Sleep(time.Millisecond)

				continue
			}

			_, writeErr := conn.Write([]byte(event))
			_ = conn.Close()

			if writeErr != nil {
				t.Fatal(writeErr)
			}

			return
		}

		t.Fatalf("the event %q was not accepted by the socket", event)
	}

	send("first")
	<-started

	for index := range 3 * queueSize {
		send("prompt " + strconv.Itoa(index))
	}

	send(textAnswer)
	close(gate)

	deadline := time.Now().Add(10 * time.Second)

	for time.Now().Before(deadline) {
		mutex.Lock()
		count := len(got)
		mutex.Unlock()

		if count == 3*queueSize+2 {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	_ = server.Close()

	done.Wait()

	mutex.Lock()
	defer mutex.Unlock()

	if len(got) != 3*queueSize+2 || got[len(got)-1] != textAnswer {
		t.Fatalf("handled %d events, want all of them with the answer last", len(got))
	}
}
