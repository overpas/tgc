package ipc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const (
	MaxEvent      = 1 << 20
	maxPath       = 103
	readWait      = time.Second
	folderMode    = 0o700
	socketMode    = 0o600
	acceptBackoff = 10 * time.Millisecond
	queueSize     = 256
)

var (
	ErrPathTooLong = errors.New("the socket path is too long for this system")
	errQueueFull   = errors.New("the event queue is full")
)

type Server struct {
	listener net.Listener
}

func Bind(ctx context.Context, path string) (net.Listener, error) {
	if len(path) > maxPath {
		return nil, ErrPathTooLong
	}

	err := os.MkdirAll(filepath.Dir(path), folderMode)
	if err != nil {
		return nil, fmt.Errorf("make the socket folder: %w", err)
	}

	err = os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove the old socket: %w", err)
	}

	var config net.ListenConfig

	listener, err := config.Listen(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen on the socket: %w", err)
	}

	err = os.Chmod(path, socketMode)
	if err != nil {
		_ = listener.Close()

		return nil, fmt.Errorf("protect the socket: %w", err)
	}

	return listener, nil
}

func Listen(ctx context.Context, path string) (*Server, error) {
	listener, err := Bind(ctx, path)
	if err != nil {
		return nil, err
	}

	return &Server{listener: listener}, nil
}

func (s *Server) Serve(
	handle func(data []byte), discardable func(data []byte) bool, report func(error),
) {
	pending := newEventQueue()

	var working sync.WaitGroup

	working.Go(func() {
		for {
			data, open := pending.pop()
			if !open {
				return
			}

			handle(data)
		}
	})

	defer working.Wait()
	defer pending.close()

	for {
		conn, err := s.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}

			time.Sleep(acceptBackoff)

			continue
		}

		data := readEvent(conn)
		if data == nil {
			continue
		}

		if !pending.push(data, discardable) {
			report(errQueueFull)
		}
	}
}

type eventQueue struct {
	mutex  sync.Mutex
	ready  *sync.Cond
	events [][]byte
	closed bool
}

func newEventQueue() *eventQueue {
	queue := &eventQueue{mutex: sync.Mutex{}, ready: nil, events: nil, closed: false}
	queue.ready = sync.NewCond(&queue.mutex)

	return queue
}

func (q *eventQueue) push(data []byte, discardable func(data []byte) bool) bool {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	if len(q.events) >= queueSize && discardable(data) {
		return false
	}

	q.events = append(q.events, data)

	q.ready.Signal()

	return true
}

func (q *eventQueue) pop() ([]byte, bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	for len(q.events) == 0 && !q.closed {
		q.ready.Wait()
	}

	if len(q.events) == 0 {
		return nil, false
	}

	data := q.events[0]
	q.events[0] = nil
	q.events = q.events[1:]

	return data, true
}

func (q *eventQueue) close() {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	q.closed = true

	q.ready.Broadcast()
}

func readEvent(conn net.Conn) []byte {
	defer func() { _ = conn.Close() }()

	err := conn.SetReadDeadline(time.Now().Add(readWait))
	if err != nil {
		return nil
	}

	data, err := io.ReadAll(io.LimitReader(conn, MaxEvent+1))
	if err != nil || len(data) > MaxEvent || len(data) == 0 {
		return nil
	}

	return data
}

func (s *Server) Close() error {
	err := s.listener.Close()
	if err != nil && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("close the socket: %w", err)
	}

	return nil
}

func Send(ctx context.Context, path string, data []byte, wait time.Duration) error {
	var dialer net.Dialer

	dialer.Timeout = wait

	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil
		}

		return fmt.Errorf("connect to the socket: %w", err)
	}

	defer func() { _ = conn.Close() }()

	err = conn.SetDeadline(time.Now().Add(wait))
	if err != nil {
		return fmt.Errorf("set the deadline: %w", err)
	}

	_, err = conn.Write(data)
	if err != nil {
		return fmt.Errorf("write to the socket: %w", err)
	}

	return nil
}
