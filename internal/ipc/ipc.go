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
	ErrQueueFull   = errors.New("the event queue is full")
)

type Server struct {
	listener net.Listener
}

func Listen(ctx context.Context, path string) (*Server, error) {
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

	return &Server{listener: listener}, nil
}

func (s *Server) Serve(
	handle func(data []byte), discardable func(data []byte) bool, report func(error),
) {
	queue := make(chan []byte, queueSize)

	var working sync.WaitGroup

	working.Go(func() {
		for data := range queue {
			handle(data)
		}
	})

	defer working.Wait()
	defer close(queue)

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

		select {
		case queue <- data:
		default:
			if discardable(data) {
				report(ErrQueueFull)

				continue
			}

			queue <- data
		}
	}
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
