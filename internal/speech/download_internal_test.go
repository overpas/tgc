package speech

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

const (
	modelContent = "model bytes"
	linuxSystem  = "linux"
)

func TestADownloadKeepsOnlyTheExpectedFile(t *testing.T) {
	t.Parallel()

	sum := sha256.Sum256([]byte(modelContent))

	tests := []struct {
		name      string
		handler   http.HandlerFunc
		cancelled bool
		wantKept  bool
	}{
		{
			name: "the expected file",
			handler: func(res http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(res, modelContent)
			},
			cancelled: false, wantKept: true,
		},
		{
			name: "another file",
			handler: func(res http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(res, "other bytes")
			},
			cancelled: false, wantKept: false,
		},
		{
			name: "a cut connection",
			handler: func(res http.ResponseWriter, _ *http.Request) {
				res.Header().Set("Content-Length", "1000")
				_, _ = io.WriteString(res, "model")
			},
			cancelled: false, wantKept: false,
		},
		{
			name: "no such file",
			handler: func(res http.ResponseWriter, _ *http.Request) {
				res.WriteHeader(http.StatusNotFound)
			},
			cancelled: false, wantKept: false,
		},
		{
			name: "a cancelled download",
			handler: func(res http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(res, modelContent)
			},
			cancelled: true, wantKept: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(test.handler)

			t.Cleanup(server.Close)

			folder := filepath.Join(t.TempDir(), "voice")
			toolkit := &Toolkit{
				folder: folder, system: linuxSystem,
				models: []model{{
					file: speechModelFile, address: server.URL, sum: hex.EncodeToString(sum[:]),
					size: int64(len(modelContent)),
				}},
				look: nil, busy: nil,
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if test.cancelled {
				cancel()
			}

			err := toolkit.Download(ctx, func(int64, int64) {})

			left, readErr := os.ReadDir(folder)
			if readErr != nil || (err == nil) != test.wantKept || (len(left) == 1) != test.wantKept ||
				len(left) > 1 {
				t.Fatalf("error %v, files %v %v, want kept %v", err, left, readErr, test.wantKept)
			}

			if !test.wantKept {
				return
			}

			info, fileErr := os.Stat(filepath.Join(folder, speechModelFile))
			folderInfo, folderErr := os.Stat(folder)

			if errors.Join(fileErr, folderErr) != nil || info.Mode().Perm() != 0o600 ||
				folderInfo.Mode().Perm() != 0o700 {
				t.Fatalf("modes: %v %v", info, folderInfo)
			}
		})
	}
}

func TestAModelThatIsThereIsNotDownloadedAgain(t *testing.T) {
	t.Parallel()

	sum := sha256.Sum256([]byte(modelContent))
	folder := t.TempDir()

	err := os.WriteFile(filepath.Join(folder, speechModelFile), []byte(modelContent), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	toolkit := &Toolkit{
		folder: folder, system: linuxSystem,
		models: []model{{
			file: speechModelFile, address: "http://127.0.0.1:0/none", sum: hex.EncodeToString(sum[:]),
			size: int64(len(modelContent)),
		}},
		look: nil, busy: nil,
	}

	err = toolkit.Download(t.Context(), func(int64, int64) {})
	if err != nil {
		t.Fatalf("Download() = %v, want none", err)
	}
}
