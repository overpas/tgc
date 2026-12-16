//go:build e2e

package e2e_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const unitFileText = `[Service]
ExecStart="%s"
Restart=on-failure
`

func TestInstallScriptInstallsTheLinuxBinary(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		machine string
		arch    string
	}{
		{"x86-64 host", unameX86_64, "amd64"},
		{"aarch64 host", "aarch64", unameArm64},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			fakes := t.TempDir()
			release := t.TempDir()
			stage := t.TempDir()
			dest := filepath.Join(t.TempDir(), "bin")
			logDir := t.TempDir()
			archive := "tgc-linux-" + scenario.arch + ".tar.gz"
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

			err = errors.Join(
				err, sumErr, os.WriteFile(filepath.Join(release, "checksums.txt"), sums, 0o600),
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
				"FAKE_CURL_LOG=" + filepath.Join(logDir, "curl.log"),
				"FAKE_UNAME_S=Linux",
				"FAKE_UNAME_M=" + scenario.machine,
				"FAKE_SYSCTL=1",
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

			for _, want := range []string{"tgc setup", "Add this line to ~/.profile:"} {
				if !strings.Contains(string(out), want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestInstallScriptUpdatesARunningTgcOnLinux(t *testing.T) {
	t.Parallel()

	fakes := t.TempDir()
	release := t.TempDir()
	stage := t.TempDir()
	home := t.TempDir()
	config := filepath.Join(t.TempDir(), "config")
	dest := filepath.Join(t.TempDir(), "bin")
	logDir := t.TempDir()
	unitFile := filepath.Join(config, "systemd", "user", "tgc.service")
	script, readErr := os.ReadFile("../install.sh")

	chmod := exec.CommandContext(t.Context(), "chmod")
	chmod.Args = append(chmod.Args, "700", filepath.Join(stage, "tgc"),
		filepath.Join(dest, "tgc"), filepath.Join(fakes, "curl"),
		filepath.Join(fakes, "uname"), filepath.Join(fakes, "sysctl"))
	tar := exec.CommandContext(t.Context(), "tar")
	tar.Args = append(tar.Args, "-czf", filepath.Join(release, "tgc-linux-amd64.tar.gz"),
		"-C", stage, "tgc")
	sum := exec.CommandContext(t.Context(), "shasum")
	sum.Args = append(sum.Args, "-a", "256", "tgc-linux-amd64.tar.gz")
	sum.Dir = release

	err := errors.Join(
		readErr,
		os.MkdirAll(dest, 0o700),
		os.MkdirAll(filepath.Dir(unitFile), 0o700),
	)
	target, resolveErr := filepath.EvalSymlinks(dest)

	err = errors.Join(
		err, resolveErr,
		os.WriteFile(filepath.Join(fakes, "curl"), []byte(fakeCurl), 0o600),
		os.WriteFile(filepath.Join(fakes, "uname"), []byte(fakeUname), 0o600),
		os.WriteFile(filepath.Join(fakes, "sysctl"), []byte(fakeSysctl), 0o600),
		os.WriteFile(filepath.Join(stage, "tgc"), []byte(fakeNewTgc), 0o600),
		os.WriteFile(filepath.Join(dest, "tgc"), []byte(fakeOldTgc), 0o600),
		os.WriteFile(unitFile, []byte(strings.Replace(unitFileText, "%s", target+"/tgc", 1)), 0o600),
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
		"XDG_CONFIG_HOME=" + config,
		"TGC_INSTALL_DIR=" + dest,
		"FAKE_RELEASE=" + release,
		"FAKE_CURL_LOG=" + filepath.Join(t.TempDir(), "curl.log"),
		"FAKE_TGC_LOG=" + filepath.Join(logDir, "tgc.log"),
		"FAKE_UNAME_S=Linux",
		"FAKE_UNAME_M=" + unameX86_64,
		"FAKE_SYSCTL=0",
	}

	out, runErr := install.CombinedOutput()
	logRoot, logRootErr := os.OpenRoot(logDir)
	logged, logErr := logRoot.ReadFile("tgc.log")

	failure := errors.Join(logRootErr, logErr)
	if failure != nil {
		t.Fatalf("cannot read the results: %v", failure)
	}

	if runErr != nil || string(logged) != logStopStart {
		t.Errorf("install error = %v, tgc log = %q, want no error and %q\n%s",
			runErr, logged, logStopStart, out)
	}

	for _, word := range []string{wordAlwaysAllow, "keychain", "macOS"} {
		if strings.Contains(string(out), word) {
			t.Errorf("output names %q on Linux:\n%s", word, out)
		}
	}
}
