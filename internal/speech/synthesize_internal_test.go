package speech

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const voiceList = `Albert              en_US    # Hello! My name is Albert.
Anna                de_DE    # Hallo! Ich heiße Anna.
Daniel              en_GB    # Hello! My name is Daniel.
Eddy (German (Germany)) de_DE    # Hallo! Ich heiße Eddy.
Eddy (English (US)) en_US    # Hello! My name is Eddy.
Flo (French (France)) fr_FR    # Bonjour !
Nora                nb_NO    # Hei! Jeg heter Nora.
Samantha            en_US    # Hello! My name is Samantha.
Tingting            zh_CN    # Ni hao
`

func TestTheVoiceFitsTheLanguage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		language string
		want     string
		found    bool
	}{
		{"english prefers Samantha", "en", "Samantha", true},
		{"a plain name before a robot voice", "de", "Anna", true},
		{"a robot voice when there is no other", "fr", "Flo (French (France))", true},
		{"norwegian", "no", "Nora", true},
		{"chinese", "zh", "Tingting", true},
		{"no voice", "ja", "", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, found := pickVoice(voiceList, test.language)

			if got != test.want || found != test.found {
				t.Fatalf("voice = %q, %v, want %q, %v", got, found, test.want, test.found)
			}
		})
	}
}

func TestSpeechOnMacosKeepsTheTextOutOfTheArgumentsAndObeysNoCommandInIt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		ffmpeg string
		want   string
	}{
		{"opus with ffmpeg", `for last; do :; done; printf opus > "$last"`, "voice.ogg"},
		{"m4a when ffmpeg fails", `exit 1`, "voice.m4a"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			folder, bin := t.TempDir(), t.TempDir()
			standin, err := filepath.Abs("testdata/standin")

			err = errors.Join(
				err,
				os.Symlink(standin, filepath.Join(bin, "say")),
				os.WriteFile(filepath.Join(bin, "say.behavior"), []byte(`if [ "$2" = "?" ]; then
  echo 'Anna    de_DE    # Hallo'; exit 0
fi
echo "$@" > "$0.args"
cp "$2" "$0.text"
printf wave > "$4"`), 0o600),
				os.Symlink(standin, filepath.Join(bin, "ffmpeg")),
				os.WriteFile(filepath.Join(bin, "ffmpeg.behavior"), []byte(test.ffmpeg), 0o600),
				os.Symlink(standin, filepath.Join(bin, "afconvert")),
				os.WriteFile(filepath.Join(bin, "afconvert.behavior"),
					[]byte(`for last; do :; done; printf aac > "$last"`), 0o600),
			)
			if err != nil {
				t.Fatal(err)
			}

			engine := &Engine{
				folder: folder, system: macOS, models: nil,
				look: func(name string) (string, bool) { return filepath.Join(bin, name), true },
				busy: make(chan struct{}, 1),
			}

			got, err := engine.Synthesize(t.Context(), "secret [[[rate 1]]] words", "de")
			if err != nil {
				t.Fatal(err)
			}

			info, statErr := os.Stat(got.Path)
			spoken, textErr := os.ReadFile(filepath.Clean(filepath.Join(bin, "say.text")))
			args, argsErr := os.ReadFile(filepath.Clean(filepath.Join(bin, "say.args")))

			got.Discard()

			_, goneErr := os.Stat(got.Path)

			if errors.Join(statErr, textErr, argsErr) != nil || filepath.Base(got.Path) != test.want ||
				info.Mode().Perm() != 0o600 || string(spoken) != "secret [rate 1] words" ||
				strings.Contains(string(args), "secret") || !strings.Contains(string(args), "-v Anna") ||
				!errors.Is(goneErr, os.ErrNotExist) {
				t.Fatalf("path %q, spoken %q, arguments %q, after discard %v", got.Path, spoken, args,
					goneErr)
			}
		})
	}
}

func TestSpeechOnLinuxChecksTheLanguageFirst(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		language string
		voices   string
		want     string
		spoken   string
		fails    string
	}{
		{"chinese has another code", "zh", "Pty Language\n 5 cmn", "-v cmn ", "hello [x]", ""},
		{"no voice", "de", "Pty Language", "", "", "the computer has no voice for German"},
		{"an unknown code", "x!", "Pty Language\n 5 cmn", "", "", "the computer has no voice for x!"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			folder, bin := t.TempDir(), t.TempDir()
			standin, err := filepath.Abs("testdata/standin")

			err = errors.Join(
				err,
				os.Symlink(standin, filepath.Join(bin, "espeak-ng")),
				os.WriteFile(filepath.Join(bin, "espeak-ng.behavior"), []byte(`case "$1" in
--voices=*) printf '%b\n' '`+strings.ReplaceAll(test.voices, "\n", `\n`)+`'; exit 0;;
esac
echo "$@" > "$0.args"
cp "$4" "$(dirname "$0")/espeak-ng.text"
printf wave > "$6"`), 0o600),
				os.Symlink(standin, filepath.Join(bin, "ffmpeg")),
				os.WriteFile(filepath.Join(bin, "ffmpeg.behavior"),
					[]byte(`for last; do :; done; printf opus > "$last"`), 0o600),
			)
			if err != nil {
				t.Fatal(err)
			}

			engine := &Engine{
				folder: folder, system: linuxSystem, models: nil,
				look: func(name string) (string, bool) { return filepath.Join(bin, name), true },
				busy: make(chan struct{}, 1),
			}

			_, err = engine.Synthesize(t.Context(), "hello [[[x]]]", test.language)

			message := ""
			if err != nil {
				message = err.Error()
			}

			args, _ := os.ReadFile(filepath.Clean(filepath.Join(bin, "espeak-ng.args")))
			spoken, _ := os.ReadFile(filepath.Clean(filepath.Join(bin, "espeak-ng.text")))

			if message != test.fails || !strings.Contains(string(args), test.want) ||
				string(spoken) != test.spoken {
				t.Fatalf("error %q, arguments %q, text %q, want %q and %q", message, args, spoken,
					test.fails, test.want)
			}
		})
	}
}
