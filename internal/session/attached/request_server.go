package attached

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/ipc"
)

const (
	nextRoute      = "POST /next"
	resultRoute    = "POST /result"
	sendFileRoute  = "POST /send-file"
	commandsRoute  = "POST /commands"
	maxRequestBody = 1 << 16
	maxCommandBody = 1 << 22
	headerWait     = 5 * time.Second
)

type FileRequest struct {
	SessionID string
	Path      string
	Caption   string
	AsFile    bool
	Reply     func(text string)
}

type sendFileRequest struct {
	Session string `json:"session"`
	Path    string `json:"path"`
	Caption string `json:"caption"`
	AsFile  bool   `json:"asFile"`
}

type sendFileAnswer struct {
	Text string `json:"text"`
}

type nextRequest struct {
	Session string `json:"session"`
}

type nextAnswer struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Command string `json:"command,omitempty"`
	Args    string `json:"args,omitempty"`
}

type resultRequest struct {
	Session    string   `json:"session"`
	ID         string   `json:"id"`
	Entered    bool     `json:"entered"`
	Text       string   `json:"text"`
	Context    []string `json:"context"`
	Unknown    bool     `json:"unknown"`
	SessionNow string   `json:"sessionNow"`
}

func (r resultRequest) result() CommandResult {
	text := r.Text
	if text == "" {
		var shown []string

		for _, entry := range r.Context {
			if !strings.HasPrefix(entry, "<") {
				shown = append(shown, entry)
			}
		}

		text = strings.Join(shown, "\n")
	}

	return CommandResult{
		Entered: r.Entered, Refusal: "", Text: text, SessionID: r.SessionNow, Key: "", Fresh: false,
		unknown: r.Unknown,
	}
}

func (d *Driver) requestHandler(
	lifetime context.Context, handleFile func(FileRequest), emit func(Event),
) http.Handler {
	mux := http.NewServeMux()

	mux.Handle(askRoute, d.askHandler(emit))

	mux.HandleFunc(nextRoute, func(writer http.ResponseWriter, request *http.Request) {
		var body nextRequest
		if !decodeBody(writer, request, &body) || body.Session == "" {
			http.Error(writer, "bad request", http.StatusBadRequest)

			return
		}

		prompt, found := d.prompts.next(request.Context(), lifetime, body.Session)
		if !found {
			writer.WriteHeader(http.StatusNoContent)

			return
		}

		writeAnswer(writer, nextAnswer{
			ID: prompt.id, Text: prompt.text, Command: prompt.command, Args: prompt.args,
		})
	})

	mux.HandleFunc(resultRoute, func(writer http.ResponseWriter, request *http.Request) {
		var body resultRequest
		if !decodeLimited(writer, request, maxCommandBody, &body) {
			http.Error(writer, "bad request", http.StatusBadRequest)

			return
		}

		d.prompts.finish(body.Session, body.ID, body.result())
		writer.WriteHeader(http.StatusNoContent)
	})

	mux.Handle(commandsRoute, d.commandsHandler(lifetime))

	mux.HandleFunc(sendFileRoute, func(writer http.ResponseWriter, request *http.Request) {
		var body sendFileRequest
		if !decodeBody(writer, request, &body) || body.Session == "" || body.Path == "" {
			http.Error(writer, "bad request", http.StatusBadRequest)

			return
		}

		text, outcome := awaitFileAnswer(lifetime, request, body, handleFile)

		switch outcome {
		case fileAnswered:
			writeAnswer(writer, sendFileAnswer{Text: text})
		case fileStopping:
			writer.WriteHeader(http.StatusServiceUnavailable)
		case fileCallerGone:
		}
	})

	return mux
}

type fileOutcome int

const (
	fileAnswered fileOutcome = iota
	fileStopping
	fileCallerGone
)

func awaitFileAnswer(
	lifetime context.Context, request *http.Request, body sendFileRequest,
	handle func(FileRequest),
) (string, fileOutcome) {
	answered := make(chan string, 1)

	handle(FileRequest{
		SessionID: body.Session, Path: body.Path, Caption: body.Caption, AsFile: body.AsFile,
		Reply: func(text string) {
			select {
			case answered <- text:
			default:
			}
		},
	})

	select {
	case text := <-answered:
		return text, fileAnswered
	case <-lifetime.Done():
		return "", fileStopping
	case <-request.Context().Done():
		return "", fileCallerGone
	}
}

func decodeBody(writer http.ResponseWriter, request *http.Request, target any) bool {
	return decodeLimited(writer, request, maxRequestBody, target)
}

func decodeLimited(
	writer http.ResponseWriter, request *http.Request, limit int64, target any,
) bool {
	err := json.NewDecoder(http.MaxBytesReader(writer, request.Body, limit)).Decode(target)

	return err == nil
}

func writeAnswer(writer http.ResponseWriter, answer any) {
	data, err := json.Marshal(answer)
	if err != nil {
		http.Error(writer, "encode the answer", http.StatusInternalServerError)

		return
	}

	writer.Header().Set("Content-Type", "application/json")

	_, _ = writer.Write(data)
}

type RequestServer struct {
	driver  *Driver
	server  *http.Server
	serving sync.WaitGroup
}

func (d *Driver) ServeRequests(
	ctx context.Context, path string, handleFile func(FileRequest), emit func(Event),
) (*RequestServer, error) {
	listener, err := ipc.Bind(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open the request socket: %w", err)
	}

	server := new(http.Server)
	server.Handler = d.requestHandler(ctx, handleFile, emit)
	server.ReadHeaderTimeout = headerWait

	current := &RequestServer{driver: d, server: server, serving: sync.WaitGroup{}}

	current.serving.Go(func() { _ = current.server.Serve(listener) })

	return current, nil
}

func (s *RequestServer) Close() error {
	s.driver.releaseRequests()

	err := s.server.Close()

	s.serving.Wait()

	if err != nil {
		return fmt.Errorf("close the request socket: %w", err)
	}

	return nil
}
