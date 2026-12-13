//go:build e2e

package e2e_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	installArm64  = "arm64"
	installX86_64 = "x86_64"
)

const fakeCurl = `#!/bin/sh
out=""
url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
echo "$url" >> "$FAKE_CURL_LOG"
file="$FAKE_RELEASE/${url##*/}"
[ -f "$file" ] || exit 22
cp "$file" "$out"
`

const fakeUname = `#!/bin/sh
case "$1" in
  -s) echo "$FAKE_UNAME_S" ;;
  -m) echo "$FAKE_UNAME_M" ;;
esac
`

const fakeSysctl = `#!/bin/sh
echo "$FAKE_SYSCTL"
`

const fakeTgc = `#!/bin/sh
echo "fake tgc"
`

func TestInstallScriptInstallsTheMatchingBinary(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		machine string
		sysctl  string
		arch    string
	}{
		{"arm64 host", installArm64, "1", installArm64},
		{"intel host", installX86_64, "0", "amd64"},
		{"intel shell under Rosetta", installX86_64, "1", installArm64},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			fakes := t.TempDir()
			release := t.TempDir()
			stage := t.TempDir()
			dest := filepath.Join(t.TempDir(), "bin")
			logDir := t.TempDir()
			sumsPath := filepath.Join(release, "checksums.txt")
			archive := "tgc-darwin-" + scenario.arch + ".tar.gz"
			script, readErr := os.ReadFile("../install.sh")

			chmod := exec.CommandContext(t.Context(), "chmod")
			chmod.Args = append(chmod.Args, "700", filepath.Join(stage, "tgc"),
				filepath.Join(fakes, "curl"), filepath.Join(fakes, "uname"),
				filepath.Join(fakes, "sysctl"))
			tar := exec.CommandContext(t.Context(), "tar")
			tar.Args = append(tar.Args, "-czf", filepath.Join(release, archive), "-C", stage, "tgc")
			sum := exec.CommandContext(t.Context(), "shasum")
			sum.Args = append(sum.Args, "-a", "256", archive)
			sum.Dir = release

			err := errors.Join(
				readErr,
				os.WriteFile(filepath.Join(fakes, "curl"), []byte(fakeCurl), 0o600),
				os.WriteFile(filepath.Join(fakes, "uname"), []byte(fakeUname), 0o600),
				os.WriteFile(filepath.Join(fakes, "sysctl"), []byte(fakeSysctl), 0o600),
				os.WriteFile(filepath.Join(stage, "tgc"), []byte(fakeTgc), 0o600),
				chmod.Run(),
				tar.Run(),
			)
			sums, sumErr := sum.Output()

			err = errors.Join(err, sumErr, os.WriteFile(sumsPath, sums, 0o600))
			if err != nil {
				t.Fatalf("cannot prepare the test: %v", err)
			}

			install := exec.CommandContext(t.Context(), "bash", "-s")
			install.Stdin = bytes.NewReader(script)
			install.Env = []string{
				"PATH=" + fakes + ":/usr/bin:/bin",
				"HOME=" + t.TempDir(),
				"TGC_INSTALL_DIR=" + dest,
				"FAKE_RELEASE=" + release,
				"FAKE_CURL_LOG=" + filepath.Join(logDir, "curl.log"),
				"FAKE_UNAME_S=Darwin",
				"FAKE_UNAME_M=" + scenario.machine,
				"FAKE_SYSCTL=" + scenario.sysctl,
			}

			out, runErr := install.CombinedOutput()
			logRoot, rootErr := os.OpenRoot(logDir)
			logged, logErr := logRoot.ReadFile("curl.log")
			installed := exec.CommandContext(t.Context(), "env")
			installed.Args = append(installed.Args, filepath.Join(dest, "tgc"))
			ran, ranErr := installed.Output()

			failure := errors.Join(runErr, rootErr, logErr, ranErr)
			if failure != nil {
				t.Fatalf("install failed: %v\n%s", failure, out)
			}

			wantURL := "https://github.com/overpas/tgc/releases/latest/download/" + archive
			if !strings.Contains(string(logged), wantURL+"\n") {
				t.Errorf("curl log = %q, want the URL %q", logged, wantURL)
			}

			if string(ran) != "fake tgc\n" {
				t.Errorf("installed tgc printed %q, want %q", ran, "fake tgc\n")
			}

			for _, want := range []string{"tgc setup", "export PATH=\"" + dest + ":$PATH\""} {
				if !strings.Contains(string(out), want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestInstallScriptRefusesABadChecksum(t *testing.T) {
	t.Parallel()

	fakes := t.TempDir()
	release := t.TempDir()
	stage := t.TempDir()
	dest := filepath.Join(t.TempDir(), "bin")
	script, readErr := os.ReadFile("../install.sh")

	chmod := exec.CommandContext(t.Context(), "chmod")
	chmod.Args = append(chmod.Args, "700", filepath.Join(stage, "tgc"),
		filepath.Join(fakes, "curl"), filepath.Join(fakes, "uname"), filepath.Join(fakes, "sysctl"))
	tar := exec.CommandContext(t.Context(), "tar")
	tar.Args = append(tar.Args, "-czf", filepath.Join(release, "tgc-darwin-arm64.tar.gz"),
		"-C", stage, "tgc")

	err := errors.Join(
		readErr,
		os.WriteFile(filepath.Join(fakes, "curl"), []byte(fakeCurl), 0o600),
		os.WriteFile(filepath.Join(fakes, "uname"), []byte(fakeUname), 0o600),
		os.WriteFile(filepath.Join(fakes, "sysctl"), []byte(fakeSysctl), 0o600),
		os.WriteFile(filepath.Join(stage, "tgc"), []byte(fakeTgc), 0o600),
		chmod.Run(),
		tar.Run(),
		os.WriteFile(filepath.Join(release, "checksums.txt"), []byte(
			strings.Repeat("0", 64)+"  tgc-darwin-arm64.tar.gz\n"), 0o600),
	)
	if err != nil {
		t.Fatalf("cannot prepare the test: %v", err)
	}

	install := exec.CommandContext(t.Context(), "bash", "-s")
	install.Stdin = bytes.NewReader(script)
	install.Env = []string{
		"PATH=" + fakes + ":/usr/bin:/bin",
		"HOME=" + t.TempDir(),
		"TGC_INSTALL_DIR=" + dest,
		"FAKE_RELEASE=" + release,
		"FAKE_CURL_LOG=" + filepath.Join(t.TempDir(), "curl.log"),
		"FAKE_UNAME_S=Darwin",
		"FAKE_UNAME_M=" + installArm64,
		"FAKE_SYSCTL=1",
	}

	out, runErr := install.CombinedOutput()
	_, statErr := os.Stat(filepath.Join(dest, "tgc"))

	if runErr == nil {
		t.Errorf("install succeeded with a bad checksum:\n%s", out)
	}

	if !strings.Contains(string(out), "checksum mismatch") {
		t.Errorf("output lacks the checksum message:\n%s", out)
	}

	if !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("tgc exists after a bad checksum: %v", statErr)
	}
}

func TestInstallScriptRefusesAnUnsupportedHost(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		system  string
		machine string
		want    string
	}{
		{"Linux", "Linux", installX86_64, "only on macOS"},
		{"unknown architecture", "Darwin", "riscv64", "unknown CPU architecture"},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			fakes := t.TempDir()
			dest := filepath.Join(t.TempDir(), "bin")
			script, readErr := os.ReadFile("../install.sh")

			chmod := exec.CommandContext(t.Context(), "chmod")
			chmod.Args = append(chmod.Args, "700", filepath.Join(fakes, "curl"),
				filepath.Join(fakes, "uname"), filepath.Join(fakes, "sysctl"))

			err := errors.Join(
				readErr,
				os.WriteFile(filepath.Join(fakes, "curl"), []byte(fakeCurl), 0o600),
				os.WriteFile(filepath.Join(fakes, "uname"), []byte(fakeUname), 0o600),
				os.WriteFile(filepath.Join(fakes, "sysctl"), []byte(fakeSysctl), 0o600),
				chmod.Run(),
			)
			if err != nil {
				t.Fatalf("cannot prepare the test: %v", err)
			}

			install := exec.CommandContext(t.Context(), "bash", "-s")
			install.Stdin = bytes.NewReader(script)
			install.Env = []string{
				"PATH=" + fakes + ":/usr/bin:/bin",
				"HOME=" + t.TempDir(),
				"TGC_INSTALL_DIR=" + dest,
				"FAKE_RELEASE=" + t.TempDir(),
				"FAKE_CURL_LOG=" + filepath.Join(t.TempDir(), "curl.log"),
				"FAKE_UNAME_S=" + scenario.system,
				"FAKE_UNAME_M=" + scenario.machine,
				"FAKE_SYSCTL=0",
			}

			out, runErr := install.CombinedOutput()
			_, statErr := os.Stat(filepath.Join(dest, "tgc"))

			if runErr == nil {
				t.Errorf("install succeeded on an unsupported host:\n%s", out)
			}

			if !strings.Contains(string(out), scenario.want) {
				t.Errorf("output lacks %q:\n%s", scenario.want, out)
			}

			if !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("tgc exists on an unsupported host: %v", statErr)
			}
		})
	}
}
