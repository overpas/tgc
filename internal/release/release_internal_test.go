package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

const (
	arm        = "tgc-darwin-arm64.tar.gz"
	oldVersion = "0.1.0"
	newVersion = "0.2.0"
	candidate  = "0.1.0-rc1"
)

func TestNewerComparesVersionsAsSemver(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		candidate string
		current   string
		newer     bool
		fails     bool
	}{
		{"higher patch", "0.1.1", oldVersion, true, false},
		{"higher minor beats patch", newVersion, "0.1.9", true, false},
		{"higher major", "1.0.0", "0.9.9", true, false},
		{"numbers compare as numbers", "0.10.0", "0.9.0", true, false},
		{"equal", oldVersion, oldVersion, false, false},
		{"older", oldVersion, newVersion, false, false},
		{"release beats its prerelease", oldVersion, candidate, true, false},
		{"prerelease is below its release", candidate, oldVersion, false, false},
		{"later prerelease", "0.1.0-rc2", candidate, true, false},
		{"numeric prerelease part", "0.1.0-dev10", "0.1.0-dev9", false, false},
		{"numeric identifiers", "0.1.0-2", "0.1.0-10", false, false},
		{"longer prerelease", "0.1.0-rc.1.1", "0.1.0-rc.1", true, false},
		{"development build", newVersion, "dev", false, true},
		{"garbage candidate", "latest", oldVersion, false, true},
		{"two parts", "0.1", oldVersion, false, true},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			newer, err := Newer(testCase.candidate, testCase.current)

			if newer != testCase.newer || (err != nil) != testCase.fails {
				t.Fatalf("Newer(%q, %q) = %v, %v, want %v, fails %v",
					testCase.candidate, testCase.current, newer, err, testCase.newer, testCase.fails)
			}
		})
	}
}

func TestLatestReadsTheVersionFromTheRedirect(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		location string
		status   int
		want     string
		fails    bool
	}{
		{"absolute location", "https://example.test/o/tgc/releases/tag/v0.2.0", 302, newVersion, false},
		{"relative location", "/o/tgc/releases/tag/v0.3.1-rc1", 302, "0.3.1-rc1", false},
		{"no release yet", "/o/tgc/releases", 302, "", true},
		{"tag is no version", "/o/tgc/releases/tag/nightly", 302, "", true},
		{"no redirect", "", 200, "", true},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
				if testCase.location != "" {
					res.Header().Set("Location", testCase.location)
				}

				res.WriteHeader(testCase.status)
			}))

			t.Cleanup(server.Close)

			source := Source{base: server.URL + "/o/tgc", system: darwinOS, arch: arm64Arch}
			got, err := source.Latest(t.Context())

			if got != testCase.want || (err != nil) != testCase.fails {
				t.Fatalf("Latest = %q, %v, want %q, fails %v", got, err, testCase.want, testCase.fails)
			}
		})
	}
}

func TestFetchWritesTheBinaryOfAnArchiveWithAMatchingChecksum(t *testing.T) {
	t.Parallel()

	for _, entry := range []string{binaryName, "./" + binaryName} {
		t.Run("entry "+entry, func(t *testing.T) {
			t.Parallel()

			var archive bytes.Buffer

			zipped := gzip.NewWriter(&archive)
			writer := tar.NewWriter(zipped)
			content := []byte("binary of tgc")

			header := new(tar.Header)
			header.Name, header.Mode, header.Typeflag = entry, 0o600, tar.TypeReg
			header.Size = int64(len(content))

			err := writer.WriteHeader(header)
			if err == nil {
				_, err = writer.Write(content)
			}

			if err != nil || writer.Close() != nil || zipped.Close() != nil {
				t.Fatalf("pack the archive: %v", err)
			}

			sum := sha256.Sum256(archive.Bytes())
			line := hex.EncodeToString(sum[:]) + "  tgc-darwin-arm64.tar.gz\n"

			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case "/o/tgc/releases/download/v0.2.0/checksums.txt":
					_, _ = res.Write([]byte(line))
				case "/o/tgc/releases/download/v0.2.0/tgc-darwin-arm64.tar.gz":
					_, _ = res.Write(archive.Bytes())
				default:
					res.WriteHeader(http.StatusNotFound)
				}
			}))

			t.Cleanup(server.Close)

			folder := t.TempDir()
			root, rootErr := os.OpenRoot(folder)

			target := filepath.Join(folder, ".tgc.new")

			source := Source{base: server.URL + "/o/tgc", system: darwinOS, arch: arm64Arch}
			err = source.Fetch(t.Context(), newVersion, target)

			written, readErr := root.ReadFile(".tgc.new")
			info, statErr := root.Stat(".tgc.new")

			if rootErr != nil || err != nil || readErr != nil || statErr != nil ||
				string(written) != string(content) || info.Mode().Perm() != 0o755 {
				t.Fatalf("Fetch = %v, %v, %v, content %q, mode %v, want the binary with mode 0755",
					err, readErr, statErr, written, info.Mode())
			}
		})
	}
}

func TestFetchRefusesADamagedOrIncompleteRelease(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		entry string
		hash  string
		file  string
	}{
		{"checksum of other content", binaryName, hex.EncodeToString(make([]byte, sha256.Size)), arm},
		{"no line for the archive", binaryName, "", "tgc-darwin-amd64.tar.gz"},
		{"archive without tgc", "README", "", arm},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			var archive bytes.Buffer

			zipped := gzip.NewWriter(&archive)
			writer := tar.NewWriter(zipped)

			header := new(tar.Header)
			header.Name, header.Mode, header.Size, header.Typeflag = testCase.entry, 0o600, 1, tar.TypeReg

			err := writer.WriteHeader(header)
			if err == nil {
				_, err = writer.Write([]byte("x"))
			}

			if err != nil || writer.Close() != nil || zipped.Close() != nil {
				t.Fatalf("pack the archive: %v", err)
			}

			hash := testCase.hash
			if hash == "" {
				sum := sha256.Sum256(archive.Bytes())
				hash = hex.EncodeToString(sum[:])
			}

			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case "/o/tgc/releases/download/v0.2.0/checksums.txt":
					_, _ = res.Write([]byte(hash + "  " + testCase.file + "\n"))
				case "/o/tgc/releases/download/v0.2.0/" + arm:
					_, _ = res.Write(archive.Bytes())
				default:
					res.WriteHeader(http.StatusNotFound)
				}
			}))

			t.Cleanup(server.Close)

			folder := t.TempDir()

			target := filepath.Join(folder, ".tgc.new")

			source := Source{base: server.URL + "/o/tgc", system: darwinOS, arch: arm64Arch}
			err = source.Fetch(t.Context(), newVersion, target)

			entries, readErr := os.ReadDir(folder)

			if err == nil || readErr != nil || len(entries) != 0 {
				t.Fatalf("Fetch = %v, files %v (%v), want an error and no file", err, entries, readErr)
			}
		})
	}
}

func TestAssetArchPicksArm64OnlyForAnAmd64BuildOnArmHardware(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		goarch string
		probe  string
		want   string
	}{
		{"amd64 build under Rosetta", amd64Arch, "1\n", arm64Arch},
		{"amd64 build on Intel", amd64Arch, "0\n", amd64Arch},
		{"amd64 build without the answer", amd64Arch, "", amd64Arch},
		{"arm64 build", arm64Arch, "1\n", arm64Arch},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := assetArch(testCase.goarch, testCase.probe)
			if got != testCase.want {
				t.Fatalf("assetArch(%q, %q) = %q, want %q",
					testCase.goarch, testCase.probe, got, testCase.want)
			}
		})
	}
}
