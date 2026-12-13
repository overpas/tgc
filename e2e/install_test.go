//go:build e2e

package e2e_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	unameArm64  = "arm64"
	unameX86_64 = "x86_64"

	envUnameDarwin = "FAKE_UNAME_S=Darwin"
	envUnameArm64  = "FAKE_UNAME_M=arm64"
	envSysctlArm   = "FAKE_SYSCTL=1"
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

const agentFile = "<plist>\n<string>%s</string>\n</plist>\n"

const fakeOldTgc = `#!/bin/sh
echo "old $*" >> "$FAKE_TGC_LOG"
[ "$1 $FAKE_FAIL" = "stop old-stop" ] && exit 1
exit 0
`

const fakeNewTgc = `#!/bin/sh
echo "new $*" >> "$FAKE_TGC_LOG"
if [ "$1 $FAKE_FAIL" = "start new-start" ]; then
  echo "tgc: keychain access denied" >&2
  exit 1
fi
exit 0
`

func TestInstallScriptInstallsTheMatchingBinary(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		machine string
		sysctl  string
		arch    string
	}{
		{"arm64 host", unameArm64, "1", "arm64"},
		{"intel host", unameX86_64, "0", "amd64"},
		{"intel shell under Rosetta", unameX86_64, "1", "arm64"},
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
				envUnameDarwin,
				"FAKE_UNAME_M=" + scenario.machine,
				"FAKE_SYSCTL=" + scenario.sysctl,
			}

			out, runErr := install.CombinedOutput()
			logRoot, rootErr := os.OpenRoot(logDir)
			logged, logErr := logRoot.ReadFile("curl.log")
			installed := new(exec.Cmd)
			installed.Path = filepath.Join(dest, "tgc")
			installed.Args = []string{installed.Path}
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
		envUnameDarwin,
		"FAKE_UNAME_M=" + unameArm64,
		envSysctlArm,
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
		{"Linux", "Linux", unameX86_64, "only on macOS"},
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

func TestInstallScriptStopsTgcBeforeTheUpdateAndStartsTheNewFile(t *testing.T) {
	t.Parallel()

	fakes := t.TempDir()
	release := t.TempDir()
	stage := t.TempDir()
	home := t.TempDir()
	dest := filepath.Join(t.TempDir(), "bin")
	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "tgc.log")
	agentDir := filepath.Join(home, "Library", "LaunchAgents")
	script, readErr := os.ReadFile("../install.sh")

	chmod := exec.CommandContext(t.Context(), "chmod")
	chmod.Args = append(chmod.Args, "700", filepath.Join(stage, "tgc"), filepath.Join(dest, "tgc"),
		filepath.Join(fakes, "curl"), filepath.Join(fakes, "uname"), filepath.Join(fakes, "sysctl"))
	tar := exec.CommandContext(t.Context(), "tar")
	tar.Args = append(tar.Args, "-czf", filepath.Join(release, "tgc-darwin-arm64.tar.gz"),
		"-C", stage, "tgc")
	sum := exec.CommandContext(t.Context(), "shasum")
	sum.Args = append(sum.Args, "-a", "256", "tgc-darwin-arm64.tar.gz")
	sum.Dir = release

	err := errors.Join(
		readErr,
		os.MkdirAll(dest, 0o700),
		os.MkdirAll(agentDir, 0o700),
		os.WriteFile(filepath.Join(fakes, "curl"), []byte(fakeCurl), 0o600),
		os.WriteFile(filepath.Join(fakes, "uname"), []byte(fakeUname), 0o600),
		os.WriteFile(filepath.Join(fakes, "sysctl"), []byte(fakeSysctl), 0o600),
		os.WriteFile(filepath.Join(stage, "tgc"), []byte(fakeNewTgc), 0o600),
		os.WriteFile(filepath.Join(dest, "tgc"), []byte(fakeOldTgc), 0o600),
		os.WriteFile(filepath.Join(agentDir, "com.github.overpas.tgc.plist"),
			[]byte(fmt.Sprintf(agentFile, dest+"/tgc")), 0o600),
		chmod.Run(),
		tar.Run(),
	)
	sums, sumErr := sum.Output()

	err = errors.Join(err, sumErr, os.WriteFile(filepath.Join(release, "checksums.txt"), sums, 0o600))
	if err != nil {
		t.Fatalf("cannot prepare the test: %v", err)
	}

	install := exec.CommandContext(t.Context(), "bash", "-s")
	install.Stdin = bytes.NewReader(script)
	install.Env = []string{
		"PATH=" + fakes + ":/usr/bin:/bin",
		"HOME=" + home,
		"TGC_INSTALL_DIR=" + dest,
		"FAKE_RELEASE=" + release,
		"FAKE_CURL_LOG=" + filepath.Join(t.TempDir(), "curl.log"),
		"FAKE_TGC_LOG=" + logPath,
		"FAKE_FAIL=",
		envUnameDarwin,
		envUnameArm64,
		envSysctlArm,
	}

	out, runErr := install.CombinedOutput()
	logRoot, logRootErr := os.OpenRoot(logDir)
	destRoot, destRootErr := os.OpenRoot(dest)
	logged, logErr := logRoot.ReadFile("tgc.log")
	file, fileErr := destRoot.ReadFile("tgc")

	rootsErr := errors.Join(logRootErr, destRootErr)
	if rootsErr != nil {
		t.Fatalf("cannot open the folders: %v", rootsErr)
	}

	if logErr != nil && !errors.Is(logErr, fs.ErrNotExist) {
		t.Fatalf("cannot read the log: %v", logErr)
	}

	if fileErr != nil {
		t.Fatalf("cannot read the installed file: %v", fileErr)
	}

	if (runErr != nil) != false {
		t.Errorf("install error = %v, want failure %t\n%s", runErr, false, out)
	}

	if string(logged) != "old stop\nnew start\n" {
		t.Errorf("tgc log = %q, want %q", logged, "old stop\nnew start\n")
	}

	if string(file) != fakeNewTgc {
		t.Errorf("installed file is not the expected one: %q", file)
	}

	for _, want := range []string{"Always Allow", "tgc setup"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestInstallScriptExplainsARefusedKeychainAfterTheUpdate(t *testing.T) {
	t.Parallel()

	fakes := t.TempDir()
	release := t.TempDir()
	stage := t.TempDir()
	home := t.TempDir()
	dest := filepath.Join(t.TempDir(), "bin")
	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "tgc.log")
	agentDir := filepath.Join(home, "Library", "LaunchAgents")
	script, readErr := os.ReadFile("../install.sh")

	chmod := exec.CommandContext(t.Context(), "chmod")
	chmod.Args = append(chmod.Args, "700", filepath.Join(stage, "tgc"), filepath.Join(dest, "tgc"),
		filepath.Join(fakes, "curl"), filepath.Join(fakes, "uname"), filepath.Join(fakes, "sysctl"))
	tar := exec.CommandContext(t.Context(), "tar")
	tar.Args = append(tar.Args, "-czf", filepath.Join(release, "tgc-darwin-arm64.tar.gz"),
		"-C", stage, "tgc")
	sum := exec.CommandContext(t.Context(), "shasum")
	sum.Args = append(sum.Args, "-a", "256", "tgc-darwin-arm64.tar.gz")
	sum.Dir = release

	err := errors.Join(
		readErr,
		os.MkdirAll(dest, 0o700),
		os.MkdirAll(agentDir, 0o700),
		os.WriteFile(filepath.Join(fakes, "curl"), []byte(fakeCurl), 0o600),
		os.WriteFile(filepath.Join(fakes, "uname"), []byte(fakeUname), 0o600),
		os.WriteFile(filepath.Join(fakes, "sysctl"), []byte(fakeSysctl), 0o600),
		os.WriteFile(filepath.Join(stage, "tgc"), []byte(fakeNewTgc), 0o600),
		os.WriteFile(filepath.Join(dest, "tgc"), []byte(fakeOldTgc), 0o600),
		os.WriteFile(filepath.Join(agentDir, "com.github.overpas.tgc.plist"),
			[]byte(fmt.Sprintf(agentFile, dest+"/tgc")), 0o600),
		chmod.Run(),
		tar.Run(),
	)
	sums, sumErr := sum.Output()

	err = errors.Join(err, sumErr, os.WriteFile(filepath.Join(release, "checksums.txt"), sums, 0o600))
	if err != nil {
		t.Fatalf("cannot prepare the test: %v", err)
	}

	install := exec.CommandContext(t.Context(), "bash", "-s")
	install.Stdin = bytes.NewReader(script)
	install.Env = []string{
		"PATH=" + fakes + ":/usr/bin:/bin",
		"HOME=" + home,
		"TGC_INSTALL_DIR=" + dest,
		"FAKE_RELEASE=" + release,
		"FAKE_CURL_LOG=" + filepath.Join(t.TempDir(), "curl.log"),
		"FAKE_TGC_LOG=" + logPath,
		"FAKE_FAIL=new-start",
		envUnameDarwin,
		envUnameArm64,
		envSysctlArm,
	}

	out, runErr := install.CombinedOutput()
	logRoot, logRootErr := os.OpenRoot(logDir)
	destRoot, destRootErr := os.OpenRoot(dest)
	logged, logErr := logRoot.ReadFile("tgc.log")
	file, fileErr := destRoot.ReadFile("tgc")

	rootsErr := errors.Join(logRootErr, destRootErr)
	if rootsErr != nil {
		t.Fatalf("cannot open the folders: %v", rootsErr)
	}

	if logErr != nil && !errors.Is(logErr, fs.ErrNotExist) {
		t.Fatalf("cannot read the log: %v", logErr)
	}

	if fileErr != nil {
		t.Fatalf("cannot read the installed file: %v", fileErr)
	}

	if (runErr != nil) != true {
		t.Errorf("install error = %v, want failure %t\n%s", runErr, true, out)
	}

	if string(logged) != "old stop\nnew start\n" {
		t.Errorf("tgc log = %q, want %q", logged, "old stop\nnew start\n")
	}

	if string(file) != fakeNewTgc {
		t.Errorf("installed file is not the expected one: %q", file)
	}

	for _, want := range []string{"keychain access denied", "tgc start", "Always Allow"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestInstallScriptKeepsTheOldFileWhenTgcDoesNotStop(t *testing.T) {
	t.Parallel()

	fakes := t.TempDir()
	release := t.TempDir()
	stage := t.TempDir()
	home := t.TempDir()
	dest := filepath.Join(t.TempDir(), "bin")
	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "tgc.log")
	agentDir := filepath.Join(home, "Library", "LaunchAgents")
	script, readErr := os.ReadFile("../install.sh")

	chmod := exec.CommandContext(t.Context(), "chmod")
	chmod.Args = append(chmod.Args, "700", filepath.Join(stage, "tgc"), filepath.Join(dest, "tgc"),
		filepath.Join(fakes, "curl"), filepath.Join(fakes, "uname"), filepath.Join(fakes, "sysctl"))
	tar := exec.CommandContext(t.Context(), "tar")
	tar.Args = append(tar.Args, "-czf", filepath.Join(release, "tgc-darwin-arm64.tar.gz"),
		"-C", stage, "tgc")
	sum := exec.CommandContext(t.Context(), "shasum")
	sum.Args = append(sum.Args, "-a", "256", "tgc-darwin-arm64.tar.gz")
	sum.Dir = release

	err := errors.Join(
		readErr,
		os.MkdirAll(dest, 0o700),
		os.MkdirAll(agentDir, 0o700),
		os.WriteFile(filepath.Join(fakes, "curl"), []byte(fakeCurl), 0o600),
		os.WriteFile(filepath.Join(fakes, "uname"), []byte(fakeUname), 0o600),
		os.WriteFile(filepath.Join(fakes, "sysctl"), []byte(fakeSysctl), 0o600),
		os.WriteFile(filepath.Join(stage, "tgc"), []byte(fakeNewTgc), 0o600),
		os.WriteFile(filepath.Join(dest, "tgc"), []byte(fakeOldTgc), 0o600),
		os.WriteFile(filepath.Join(agentDir, "com.github.overpas.tgc.plist"),
			[]byte(fmt.Sprintf(agentFile, dest+"/tgc")), 0o600),
		chmod.Run(),
		tar.Run(),
	)
	sums, sumErr := sum.Output()

	err = errors.Join(err, sumErr, os.WriteFile(filepath.Join(release, "checksums.txt"), sums, 0o600))
	if err != nil {
		t.Fatalf("cannot prepare the test: %v", err)
	}

	install := exec.CommandContext(t.Context(), "bash", "-s")
	install.Stdin = bytes.NewReader(script)
	install.Env = []string{
		"PATH=" + fakes + ":/usr/bin:/bin",
		"HOME=" + home,
		"TGC_INSTALL_DIR=" + dest,
		"FAKE_RELEASE=" + release,
		"FAKE_CURL_LOG=" + filepath.Join(t.TempDir(), "curl.log"),
		"FAKE_TGC_LOG=" + logPath,
		"FAKE_FAIL=old-stop",
		envUnameDarwin,
		envUnameArm64,
		envSysctlArm,
	}

	out, runErr := install.CombinedOutput()
	logRoot, logRootErr := os.OpenRoot(logDir)
	destRoot, destRootErr := os.OpenRoot(dest)
	logged, logErr := logRoot.ReadFile("tgc.log")
	file, fileErr := destRoot.ReadFile("tgc")

	rootsErr := errors.Join(logRootErr, destRootErr)
	if rootsErr != nil {
		t.Fatalf("cannot open the folders: %v", rootsErr)
	}

	if logErr != nil && !errors.Is(logErr, fs.ErrNotExist) {
		t.Fatalf("cannot read the log: %v", logErr)
	}

	if fileErr != nil {
		t.Fatalf("cannot read the installed file: %v", fileErr)
	}

	if (runErr != nil) != true {
		t.Errorf("install error = %v, want failure %t\n%s", runErr, true, out)
	}

	if string(logged) != "old stop\n" {
		t.Errorf("tgc log = %q, want %q", logged, "old stop\n")
	}

	if string(file) != fakeOldTgc {
		t.Errorf("installed file is not the expected one: %q", file)
	}

	for _, want := range []string{"cannot stop tgc in the background", "Nothing is installed"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestInstallScriptRunsNoTgcOnAFirstInstall(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		agent string
	}{
		{"no agent file", ""},
		{"agent file of another tgc file", fmt.Sprintf(agentFile, "/elsewhere/tgc")},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			fakes := t.TempDir()
			release := t.TempDir()
			stage := t.TempDir()
			home := t.TempDir()
			dest := filepath.Join(t.TempDir(), "bin")
			logDir := t.TempDir()
			logPath := filepath.Join(logDir, "tgc.log")
			agentDir := filepath.Join(home, "Library", "LaunchAgents")
			script, readErr := os.ReadFile("../install.sh")

			chmod := exec.CommandContext(t.Context(), "chmod")
			chmod.Args = append(chmod.Args, "700", filepath.Join(stage, "tgc"),
				filepath.Join(fakes, "curl"), filepath.Join(fakes, "uname"),
				filepath.Join(fakes, "sysctl"))
			tar := exec.CommandContext(t.Context(), "tar")
			tar.Args = append(tar.Args, "-czf", filepath.Join(release, "tgc-darwin-arm64.tar.gz"),
				"-C", stage, "tgc")
			sum := exec.CommandContext(t.Context(), "shasum")
			sum.Args = append(sum.Args, "-a", "256", "tgc-darwin-arm64.tar.gz")
			sum.Dir = release

			err := errors.Join(
				readErr,
				os.MkdirAll(dest, 0o700),
				os.MkdirAll(agentDir, 0o700),
				os.WriteFile(filepath.Join(fakes, "curl"), []byte(fakeCurl), 0o600),
				os.WriteFile(filepath.Join(fakes, "uname"), []byte(fakeUname), 0o600),
				os.WriteFile(filepath.Join(fakes, "sysctl"), []byte(fakeSysctl), 0o600),
				os.WriteFile(filepath.Join(stage, "tgc"), []byte(fakeNewTgc), 0o600),
				chmod.Run(),
				tar.Run(),
			)
			sums, sumErr := sum.Output()

			err = errors.Join(err, sumErr,
				os.WriteFile(filepath.Join(release, "checksums.txt"), sums, 0o600))
			if scenario.agent != "" {
				err = errors.Join(err, os.WriteFile(
					filepath.Join(agentDir, "com.github.overpas.tgc.plist"),
					[]byte(scenario.agent), 0o600))
			}

			if err != nil {
				t.Fatalf("cannot prepare the test: %v", err)
			}

			install := exec.CommandContext(t.Context(), "bash", "-s")
			install.Stdin = bytes.NewReader(script)
			install.Env = []string{
				"PATH=" + fakes + ":/usr/bin:/bin",
				"HOME=" + home,
				"TGC_INSTALL_DIR=" + dest,
				"FAKE_RELEASE=" + release,
				"FAKE_CURL_LOG=" + filepath.Join(t.TempDir(), "curl.log"),
				"FAKE_TGC_LOG=" + logPath,
				envUnameDarwin,
				envUnameArm64,
				envSysctlArm,
			}

			out, runErr := install.CombinedOutput()
			_, logErr := os.Stat(logPath)

			if runErr != nil {
				t.Fatalf("install failed: %v\n%s", runErr, out)
			}

			if !errors.Is(logErr, fs.ErrNotExist) {
				t.Errorf("tgc ran during a first install, log state: %v", logErr)
			}

			if !strings.Contains(string(out), "tgc setup") {
				t.Errorf("output lacks the setup step:\n%s", out)
			}

			if strings.Contains(string(out), "Always Allow") {
				t.Errorf("output names the keychain prompt on a first install:\n%s", out)
			}
		})
	}
}
