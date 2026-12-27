package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/overpas/tgc/internal/speech"
)

func TestTheSetupQuestionAboutVoiceMessagesTakesOnlyAYesAsAYes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		before    speech.Choice
		typed     string
		want      speech.Choice
		wantAsked bool
	}{
		{
			name: "no", before: speech.Choice{Asked: false, On: false}, typed: "n\n",
			want: speech.Choice{Asked: true, On: false}, wantAsked: true,
		},
		{
			name: "only enter", before: speech.Choice{Asked: false, On: false}, typed: "\n",
			want: speech.Choice{Asked: true, On: false}, wantAsked: true,
		},
		{
			name: "no person", before: speech.Choice{Asked: false, On: false}, typed: "",
			want: speech.Choice{Asked: false, On: false}, wantAsked: true,
		},
		{
			name: "asked before", before: speech.Choice{Asked: true, On: false}, typed: "y\n",
			want: speech.Choice{Asked: true, On: false}, wantAsked: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			engine := speech.New(t.TempDir())

			if test.before.Asked {
				err := engine.SaveChoice(test.before.On)
				if err != nil {
					t.Fatal(err)
				}
			}

			null, err := os.Open(os.DevNull)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = null.Close() })

			out := new(bytes.Buffer)
			term := terminal{
				stdin: null, reader: bufio.NewReader(strings.NewReader(test.typed)),
				stdout: out, stderr: io.Discard,
			}

			err = offerVoice(t.Context(), term, engine)

			got, readErr := engine.Choice()
			asked := strings.Contains(out.String(), "Turn on voice messages? [y/N] ")

			if err != nil || readErr != nil || got != test.want || asked != test.wantAsked {
				t.Fatalf("choice = %+v, asked %v, %v %v, output %q", got, asked, err, readErr, out)
			}
		})
	}
}

func TestVoiceOffSaysThatTheProgramsStay(t *testing.T) {
	t.Parallel()

	engine := speech.New(t.TempDir())
	out := new(bytes.Buffer)
	term := terminal{stdin: nil, reader: nil, stdout: out, stderr: io.Discard}

	err := engine.SaveChoice(true)
	if err != nil {
		t.Fatal(err)
	}

	err = voiceOff(term, engine)

	if err != nil || engine.On() || !strings.Contains(out.String(), "The programs stay") {
		t.Fatalf("on %v, %v, output %q", engine.On(), err, out)
	}
}

func TestAnotherWordAfterTheVoiceCommandGetsItsUsage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	term := terminal{stdin: nil, reader: nil, stdout: io.Discard, stderr: io.Discard}

	err := voice(t.Context(), term, []string{"maybe"})

	if err == nil || err.Error() != "Use tgc voice, tgc voice on or tgc voice off." {
		t.Fatalf("voice() = %v, want the usage", err)
	}
}

type fakeEngine struct {
	choice     speech.Choice
	missing    speech.Missing
	brew       bool
	models     bool
	installed  int
	downloaded int
}

func (e *fakeEngine) Choice() (speech.Choice, error) {
	return e.choice, nil
}

func (e *fakeEngine) SaveChoice(on bool) error {
	e.choice = speech.Choice{Asked: true, On: on}

	return nil
}

func (e *fakeEngine) MissingPrograms() speech.Missing {
	return e.missing
}

func (e *fakeEngine) ShouldInstallWhisper() bool {
	return e.brew
}

func (e *fakeEngine) InstallWhisper(_ context.Context, _, _ io.Writer) error {
	e.installed++
	e.missing.Messages = nil

	return nil
}

func (e *fakeEngine) CheckDetector(context.Context) error {
	return nil
}

func (e *fakeEngine) DownloadSize() int64 {
	return 488_000_000
}

func (e *fakeEngine) ModelsPresent() bool {
	return e.models
}

func (e *fakeEngine) Download(context.Context, func(done, total int64)) error {
	e.downloaded++
	e.models = true

	return nil
}

func (e *fakeEngine) RemoveModels() error {
	e.models = false

	return nil
}

func TestTheSetupQuestionNamesWhatAYesInstallsAndTheDownloadSize(t *testing.T) {
	t.Parallel()

	engine := &fakeEngine{
		choice:  speech.Choice{Asked: false, On: false},
		missing: speech.Missing{Messages: nil, Answers: nil},
		brew:    false, models: false, installed: 0, downloaded: 0,
	}

	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = null.Close() })

	out := new(bytes.Buffer)
	term := terminal{
		stdin: null, reader: bufio.NewReader(strings.NewReader("n\n")),
		stdout: out, stderr: io.Discard,
	}

	err = offerVoice(t.Context(), term, engine)

	want := voiceOfferInstall + ", about 488 MB.\nTurn on voice messages? [y/N] "
	if err != nil || !strings.Contains(out.String(), want) || engine.downloaded != 0 {
		t.Fatalf("%v, output %q, want %q", err, out, want)
	}
}

func TestVoiceOnInstallsAndDownloadsOnlyWhatItCan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		brew       bool
		fails      string
		output     string
		installed  int
		downloaded int
		on         bool
	}{
		{
			name: "a program is missing", brew: false,
			fails:  "Install these programs, then run tgc voice on again: whisper-cli. " + voiceInstallHint,
			output: "", installed: 0, downloaded: 0, on: false,
		},
		{
			name: "homebrew installs it", brew: true, fails: "",
			output: "tgc installs whisper.cpp with Homebrew.\n" +
				"tgc downloads the speech model, about 488 MB.\nVoice messages are on.\n",
			installed: 1, downloaded: 1, on: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			engine := &fakeEngine{
				choice:  speech.Choice{Asked: false, On: false},
				missing: speech.Missing{Messages: []string{"whisper-cli"}, Answers: nil},
				brew:    test.brew, models: false, installed: 0, downloaded: 0,
			}
			out := new(bytes.Buffer)
			term := terminal{stdin: nil, reader: nil, stdout: out, stderr: io.Discard}

			err := voiceOn(t.Context(), term, engine)

			failure := ""
			if err != nil {
				failure = err.Error()
			}

			if failure != test.fails || out.String() != test.output ||
				engine.installed != test.installed || engine.downloaded != test.downloaded ||
				engine.choice.On != test.on {
				t.Fatalf("error %q, output %q, engine %+v", failure, out, engine)
			}
		})
	}
}

func TestTheVoiceCommandNamesEachMissingPart(t *testing.T) {
	t.Parallel()

	engine := &fakeEngine{
		choice: speech.Choice{Asked: true, On: false},
		missing: speech.Missing{
			Messages: []string{"whisper-cli", "ffmpeg"}, Answers: []string{"espeak-ng", "ffmpeg"},
		},
		brew: false, models: false, installed: 0, downloaded: 0,
	}
	out := new(bytes.Buffer)
	term := terminal{stdin: nil, reader: nil, stdout: out, stderr: io.Discard}

	err := showVoice(term, engine)

	want := "Voice messages are off. Turn them on with tgc voice on.\n" +
		"Missing: whisper-cli, ffmpeg.\nMissing: the speech model.\n" +
		"Missing for voice answers: espeak-ng, ffmpeg.\n"
	if err != nil || out.String() != want {
		t.Fatalf("%v, output %q, want %q", err, out, want)
	}
}
