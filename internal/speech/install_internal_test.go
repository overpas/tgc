package speech

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInstallRunsOnlyHomebrewWithNoAdministratorRights(t *testing.T) {
	t.Parallel()

	bin := t.TempDir()
	standin, err := filepath.Abs("testdata/standin")

	err = errors.Join(
		err,
		os.Symlink(standin, filepath.Join(bin, "brew")),
		os.WriteFile(filepath.Join(bin, "brew.behavior"), []byte(`echo "$@"`), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	engine := &Engine{
		folder: t.TempDir(), system: macOS, models: nil,
		look: func(name string) (string, bool) { return filepath.Join(bin, name), name == brewProgram },
		busy: nil,
	}

	var out strings.Builder

	installable := engine.ShouldInstallWhisper()
	err = engine.InstallWhisper(t.Context(), &out, io.Discard)

	if !installable || err != nil || out.String() != "install whisper.cpp\n" {
		t.Fatalf("can install %v, %v, ran brew %q", installable, err, out.String())
	}
}

func TestOnlyAMacWithHomebrewGetsAnInstallAndEachSystemNamesItsMissingPrograms(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		system      string
		programs    []string
		installable bool
		messages    []string
		answers     []string
	}{
		{"bare mac", macOS, []string{convertProgram}, false, []string{whisperProgram}, nil},
		{
			"mac with brew", macOS,
			[]string{convertProgram, brewProgram},
			true,
			[]string{whisperProgram},
			nil,
		},
		{
			"bare linux", linuxSystem,
			[]string{brewProgram},
			false,
			[]string{whisperProgram, ffmpegProgram},
			[]string{espeakProgram, ffmpegProgram},
		},
		{
			"linux with no voice", linuxSystem,
			[]string{whisperProgram, ffmpegProgram},
			false,
			nil,
			[]string{espeakProgram},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			engine := &Engine{
				folder: t.TempDir(), system: test.system, models: nil,
				look: func(name string) (string, bool) {
					return name, slices.Contains(test.programs, name)
				},
				busy: nil,
			}

			missing := engine.MissingPrograms()

			if engine.ShouldInstallWhisper() != test.installable ||
				!slices.Equal(missing.Messages, test.messages) ||
				!slices.Equal(missing.Answers, test.answers) {
				t.Fatalf("can install %v, missing %+v", engine.ShouldInstallWhisper(), missing)
			}
		})
	}
}

func TestAWhisperWithNoSpeechDetectorIsTooOld(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		help string
		want bool
	}{
		{"with the detector", `echo "  --vad  use VAD" >&2`, true},
		{"without the detector", `echo "  -f FNAME" >&2`, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			bin := t.TempDir()
			standin, err := filepath.Abs("testdata/standin")

			err = errors.Join(
				err,
				os.Symlink(standin, filepath.Join(bin, "whisper-cli")),
				os.WriteFile(filepath.Join(bin, "whisper-cli.behavior"), []byte(test.help), 0o600),
			)
			if err != nil {
				t.Fatal(err)
			}

			engine := &Engine{
				folder: t.TempDir(), system: linuxSystem, models: nil,
				look: func(name string) (string, bool) { return filepath.Join(bin, name), true },
				busy: nil,
			}

			got := engine.CheckDetector(t.Context())

			if (got == nil) != test.want {
				t.Fatalf("CheckDetector() = %v, want success %v", got, test.want)
			}
		})
	}
}
