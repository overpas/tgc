package main

import (
	"bufio"
	"bytes"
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

			parts := speech.New(t.TempDir())

			err := parts.SaveChoice(test.before)
			if err != nil {
				t.Fatal(err)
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

			err = offerVoice(t.Context(), term, parts)

			got, readErr := parts.Choice()
			asked := strings.Contains(out.String(), "Turn on voice messages? [y/N] ")

			if err != nil || readErr != nil || got != test.want || asked != test.wantAsked {
				t.Fatalf("choice = %+v, asked %v, %v %v, output %q", got, asked, err, readErr, out)
			}
		})
	}
}

func TestVoiceOffSaysThatTheProgramsStay(t *testing.T) {
	t.Parallel()

	parts := speech.New(t.TempDir())
	out := new(bytes.Buffer)
	term := terminal{stdin: nil, reader: nil, stdout: out, stderr: io.Discard}

	err := parts.SaveChoice(speech.Choice{Asked: true, On: true})
	if err != nil {
		t.Fatal(err)
	}

	err = voiceOff(term, parts)

	if err != nil || parts.On() || !strings.Contains(out.String(), "The programs stay") {
		t.Fatalf("on %v, %v, output %q", parts.On(), err, out)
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
