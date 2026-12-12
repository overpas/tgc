package bot

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDownloadGivesTheBytesOfAVoiceFileId(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/getFile"):
			_, _ = io.WriteString(res,
				`{"ok":true,"result":{"file_id":"voice-1","file_size":5,"file_path":"voice/a.oga"}}`)
		case req.URL.Path == "/file/bot123:tok/voice/a.oga":
			_, _ = io.WriteString(res, "bytes")
		default:
			res.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	var destination bytes.Buffer

	err := New(server.URL, "123:tok", 7, nil).Download(t.Context(), "voice-1", 100, &destination)

	if err != nil || destination.String() != "bytes" {
		t.Fatalf("Download() = %v with %q, want the bytes of the file", err, destination.String())
	}
}

func TestDownloadStopsAtTheLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		fileSize   string
		answerBody string
		limit      int64
	}{
		{name: "size from getFile", fileSize: `"file_size":50,`, answerBody: "x", limit: 10},
		{name: "size not given", fileSize: "", answerBody: strings.Repeat("x", 11), limit: 10},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
				if strings.HasSuffix(req.URL.Path, "/getFile") {
					_, _ = io.WriteString(res,
						`{"ok":true,"result":{`+test.fileSize+`"file_path":"docs/a.bin"}}`)

					return
				}

				_, _ = io.WriteString(res, test.answerBody)
			}))
			defer server.Close()

			var destination bytes.Buffer

			err := New(server.URL, "123:tok", 7, nil).Download(t.Context(), "f", test.limit, &destination)

			if !errors.Is(err, ErrFileTooLarge) {
				t.Fatalf("Download() = %v, want ErrFileTooLarge", err)
			}
		})
	}
}

func TestDownloadMapsTheTooBigAnswerAndHidesTheToken(t *testing.T) {
	t.Parallel()

	refusing := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		res.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(res,
			`{"ok":false,"error_code":400,"description":"Bad Request: file is too big"}`)
	}))
	defer refusing.Close()

	failing := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/getFile") {
			_, _ = io.WriteString(res, `{"ok":true,"result":{"file_path":"a/b"}}`)

			return
		}

		hijacker, _ := res.(http.Hijacker)

		connection, _, hijackErr := hijacker.Hijack()
		if hijackErr == nil {
			_ = connection.Close()
		}
	}))
	defer failing.Close()

	tooBig := New(refusing.URL, "123:tok", 7, nil).Download(t.Context(), "f", 10, io.Discard)
	broken := New(failing.URL, "123:tok", 7, nil).Download(t.Context(), "f", 10, io.Discard)

	if !errors.Is(tooBig, ErrFileTooLarge) {
		t.Fatalf("Download() = %v, want ErrFileTooLarge", tooBig)
	}

	if broken == nil || strings.Contains(broken.Error(), "123:tok") {
		t.Fatalf("Download() = %v, want an error with no token", broken)
	}
}
