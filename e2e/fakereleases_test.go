//go:build e2e

package e2e_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
)

const (
	releasePath  = "/o/tgc"
	archiveEntry = "tgc"
)

type fakeReleases struct {
	server      *httptest.Server
	mutex       sync.Mutex
	latestCalls int
}

func newFakeReleases(t *testing.T, tag string, binary []byte, corrupt bool) *fakeReleases {
	t.Helper()

	var archive bytes.Buffer

	zipped := gzip.NewWriter(&archive)
	packer := tar.NewWriter(zipped)
	header := new(tar.Header)
	header.Name, header.Mode, header.Typeflag = archiveEntry, 0o755, tar.TypeReg
	header.Size = int64(len(binary))

	err := packer.WriteHeader(header)
	if err == nil {
		_, err = packer.Write(binary)
	}

	if err != nil || packer.Close() != nil || zipped.Close() != nil {
		t.Fatalf("pack the new tgc: %v", err)
	}

	name := "tgc-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	sum := sha256.Sum256(archive.Bytes())

	hash := hex.EncodeToString(sum[:])
	if corrupt {
		hash = hex.EncodeToString(make([]byte, sha256.Size))
	}

	fake := &fakeReleases{server: nil, mutex: sync.Mutex{}, latestCalls: 0}
	folder := releasePath + "/releases/download/" + tag + "/"

	handler := func(res http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case releasePath + "/releases/latest":
			fake.mutex.Lock()

			fake.latestCalls++

			fake.mutex.Unlock()

			res.Header().Set("Location", releasePath+"/releases/tag/"+tag)
			res.WriteHeader(http.StatusFound)
		case folder + "checksums.txt":
			_, _ = res.Write([]byte(hash + "  " + name + "\n"))
		case folder + name:
			_, _ = res.Write(archive.Bytes())
		default:
			res.WriteHeader(http.StatusNotFound)
		}
	}

	fake.server = httptest.NewServer(http.HandlerFunc(handler))

	t.Cleanup(fake.server.Close)

	return fake
}

func (f *fakeReleases) Base() string {
	return f.server.URL + releasePath
}

func (f *fakeReleases) LatestCalls() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return f.latestCalls
}
