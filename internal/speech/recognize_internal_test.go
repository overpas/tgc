package speech

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const converterScript = `for last; do :; done; printf wave > "$last"`

const whisperScript = `echo "$@" > "$0.args"
while [ $# -gt 0 ]; do
  [ "$1" = -f ] && wave=$2
  [ "$1" = -of ] && prefix=$2
  shift
done
ls -l "$(dirname "$wave")" > "$0.listing"
cp "$(dirname "$0")/result.json" "$prefix.json"`

func TestARecordingBecomesItsWordsAndLanguageAndLeavesNoFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		system string
		result string
		want   Transcript
		fails  error
	}{
		{
			name: "speech", system: macOS,
			result: `{"result":{"language":"de"},"transcription":[{"text":" Bitte füge"},` +
				`{"text":" [BLANK_AUDIO]"},{"text":" einen Test hinzu."}]}`,
			want: Transcript{Text: "Bitte füge einen Test hinzu.", Language: "de"}, fails: nil,
		},
		{
			name: "speech on linux", system: linuxSystem,
			result: `{"result":{"language":"en"},"transcription":[{"text":" Hello."}]}`,
			want:   Transcript{Text: "Hello.", Language: "en"}, fails: nil,
		},
		{
			name: "silence", system: macOS,
			result: `{"result":{"language":"en"},"transcription":[]}`,
			want:   Transcript{Text: "", Language: ""}, fails: ErrNoWords,
		},
		{
			name: "only notes", system: macOS,
			result: `{"result":{"language":"en"},"transcription":[{"text":" (music)"},{"text":" *sighs*"}]}`,
			want:   Transcript{Text: "", Language: ""}, fails: ErrNoWords,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			folder, bin := t.TempDir(), t.TempDir()
			standin, err := filepath.Abs("testdata/standin")

			err = errors.Join(
				err,
				os.Symlink(standin, filepath.Join(bin, "whisper-cli")),
				os.WriteFile(filepath.Join(bin, "whisper-cli.behavior"), []byte(whisperScript), 0o600),
				os.Symlink(standin, filepath.Join(bin, "afconvert")),
				os.WriteFile(filepath.Join(bin, "afconvert.behavior"), []byte(converterScript), 0o600),
				os.Symlink(standin, filepath.Join(bin, "ffmpeg")),
				os.WriteFile(filepath.Join(bin, "ffmpeg.behavior"), []byte(converterScript), 0o600),
				os.WriteFile(filepath.Join(bin, "result.json"), []byte(test.result), 0o600),
				os.WriteFile(filepath.Join(folder, speechModelFile), []byte("m"), 0o600),
				os.WriteFile(filepath.Join(folder, detectorModelFile), []byte("d"), 0o600),
			)
			if err != nil {
				t.Fatal(err)
			}

			engine := &Engine{
				folder: folder, system: test.system,
				models: []model{
					{file: speechModelFile, address: "", sum: "", size: 1},
					{file: detectorModelFile, address: "", sum: "", size: 1},
				},
				look: func(name string) (string, bool) {
					path := filepath.Join(bin, name)
					_, statErr := os.Stat(path)

					return path, statErr == nil
				},
				busy: make(chan struct{}, 1),
			}

			got, err := engine.Transcribe(t.Context(), func(_ context.Context, file io.Writer) error {
				_, _ = io.WriteString(file, "sound")

				return nil
			})

			if !errors.Is(err, test.fails) || got != test.want {
				t.Fatalf("transcript = %+v, %v, want %+v, %v", got, err, test.want, test.fails)
			}

			left, err := os.ReadDir(filepath.Join(folder, "work"))
			if err != nil || len(left) != 0 {
				t.Fatalf("work folder holds %v, %v, want nothing", left, err)
			}
		})
	}
}

func TestTheFilesOfARecordingAreOnlyForTheOwnerAndTheDetectorIsOn(t *testing.T) {
	t.Parallel()

	folder, bin := t.TempDir(), t.TempDir()
	standin, err := filepath.Abs("testdata/standin")

	err = errors.Join(
		err,
		os.Symlink(standin, filepath.Join(bin, "whisper-cli")),
		os.WriteFile(filepath.Join(bin, "whisper-cli.behavior"), []byte(whisperScript), 0o600),
		os.Symlink(standin, filepath.Join(bin, "afconvert")),
		os.WriteFile(filepath.Join(bin, "afconvert.behavior"), []byte(converterScript), 0o600),
		os.WriteFile(filepath.Join(bin, "result.json"),
			[]byte(`{"result":{"language":"en"},"transcription":[{"text":" Hi"}]}`), 0o600),
		os.WriteFile(filepath.Join(folder, speechModelFile), []byte("m"), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	engine := &Engine{
		folder: folder, system: macOS,
		models: []model{{file: speechModelFile, address: "", sum: "", size: 1}},
		look: func(name string) (string, bool) {
			path := filepath.Join(bin, name)
			_, statErr := os.Stat(path)

			return path, statErr == nil
		},
		busy: make(chan struct{}, 1),
	}

	_, err = engine.Transcribe(t.Context(), func(_ context.Context, file io.Writer) error {
		_, _ = io.WriteString(file, "sound")

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	listing, listingErr := os.ReadFile(filepath.Clean(filepath.Join(bin, "whisper-cli.listing")))
	args, argsErr := os.ReadFile(filepath.Clean(filepath.Join(bin, "whisper-cli.args")))

	if errors.Join(listingErr, argsErr) != nil ||
		strings.Count(string(listing), "-rw-------") != 2 ||
		!strings.Contains(string(args), "--vad --vad-model ") ||
		!strings.Contains(string(args), " -l auto ") {
		t.Fatalf("files %q, arguments %q, %v %v", listing, args, listingErr, argsErr)
	}
}

func TestAFailureNamesTheMissingProgramAndLeavesNoFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		system   string
		programs []string
		want     string
	}{
		{"no speech program", macOS, []string{convertProgram}, "the program whisper-cli is missing"},
		{"no converter on linux", linuxSystem, []string{whisperProgram}, "the program ffmpeg is missing"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			folder := t.TempDir()

			err := os.WriteFile(filepath.Join(folder, speechModelFile), []byte("m"), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			engine := &Engine{
				folder: folder, system: test.system,
				models: []model{{file: speechModelFile, address: "", sum: "", size: 1}},
				look: func(name string) (string, bool) {
					return name, strings.Contains(strings.Join(test.programs, " "), name)
				},
				busy: make(chan struct{}, 1),
			}

			_, err = engine.Transcribe(t.Context(), func(context.Context, io.Writer) error {
				return nil
			})

			left, readErr := os.ReadDir(filepath.Join(folder, "work"))

			if err == nil || err.Error() != test.want || readErr != nil || len(left) != 0 {
				t.Fatalf("error %v, left %v %v, want %q", err, left, readErr, test.want)
			}
		})
	}
}

func TestOneRecordingAtATimeBecomesText(t *testing.T) {
	t.Parallel()

	folder, bin := t.TempDir(), t.TempDir()
	standin, err := filepath.Abs("testdata/standin")

	err = errors.Join(
		err,
		os.Symlink(standin, filepath.Join(bin, "whisper-cli")),
		os.WriteFile(filepath.Join(bin, "whisper-cli.behavior"),
			[]byte(`mkdir "$(dirname "$0")/running" || exit 1
sleep 0.2
rmdir "$(dirname "$0")/running"
`+whisperScript), 0o600),
		os.Symlink(standin, filepath.Join(bin, "ffmpeg")),
		os.WriteFile(filepath.Join(bin, "ffmpeg.behavior"), []byte(converterScript), 0o600),
		os.WriteFile(filepath.Join(bin, "result.json"),
			[]byte(`{"result":{"language":"en"},"transcription":[{"text":" Hi"}]}`), 0o600),
		os.WriteFile(filepath.Join(folder, speechModelFile), []byte("m"), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	engine := &Engine{
		folder: folder, system: linuxSystem,
		models: []model{{file: speechModelFile, address: "", sum: "", size: 1}},
		look: func(name string) (string, bool) {
			return filepath.Join(bin, name), true
		},
		busy: make(chan struct{}, 1),
	}
	failures := make([]error, 2)

	var calls sync.WaitGroup

	for index := range failures {
		calls.Go(func() {
			_, failures[index] = engine.Transcribe(t.Context(), func(context.Context, io.Writer) error {
				return nil
			})
		})
	}

	calls.Wait()

	if errors.Join(failures...) != nil {
		t.Fatalf("errors = %v, want none", failures)
	}
}

func TestAConverterThatFailsWithNoFfmpegNamesBoth(t *testing.T) {
	t.Parallel()

	folder, bin := t.TempDir(), t.TempDir()
	standin, err := filepath.Abs("testdata/standin")

	err = errors.Join(
		err,
		os.Symlink(standin, filepath.Join(bin, "afconvert")),
		os.WriteFile(filepath.Join(bin, "afconvert.behavior"), []byte("exit 1"), 0o600),
		os.WriteFile(filepath.Join(folder, speechModelFile), []byte("m"), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	engine := &Engine{
		folder: folder, system: macOS,
		models: []model{{file: speechModelFile, address: "", sum: "", size: 1}},
		look: func(name string) (string, bool) {
			return filepath.Join(bin, name), name == whisperProgram || name == convertProgram
		},
		busy: make(chan struct{}, 1),
	}

	_, err = engine.Transcribe(t.Context(), func(context.Context, io.Writer) error { return nil })

	want := "afconvert failed: run the program: exit status 1, and the program ffmpeg is missing"
	if err == nil || err.Error() != want {
		t.Fatalf("error %v, want %q", err, want)
	}
}
