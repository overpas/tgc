package speech

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	languageCode = regexp.MustCompile(`^[a-z]{2,3}$`)
	sayVoiceLine = regexp.MustCompile(`^(.+?)\s+([a-z]{2,3})[_-][A-Za-z0-9]+\s+#`)
)

const voiceListHeaderLines = 1

type Recording struct {
	Path    string
	Discard func()
}

type NoVoiceError struct {
	Language string
}

func (e NoVoiceError) Error() string {
	return "the computer has no voice for " + e.Language
}

func (e *Engine) Synthesize(ctx context.Context, text, language string) (Recording, error) {
	folder, err := e.newWorkFolder()
	if err != nil {
		return Recording{}, err
	}

	discard := func() { _ = os.RemoveAll(folder) }

	limited, cancel := context.WithTimeout(ctx, workLimit)
	defer cancel()

	path, err := e.speak(limited, folder, text, language)
	if err != nil {
		discard()

		return Recording{}, err
	}

	return Recording{Path: path, Discard: discard}, nil
}

func (e *Engine) speak(ctx context.Context, folder, text, language string) (string, error) {
	input := filepath.Join(folder, "text.txt")
	wave := filepath.Join(folder, "out.wav")

	var err error

	if e.system == macOS {
		err = e.say(ctx, input, wave, text, language)
	} else {
		err = e.espeak(ctx, input, wave, text, language)
	}

	if err != nil {
		return "", err
	}

	err = keepPrivate(wave)
	if err != nil {
		return "", err
	}

	path, err := e.compress(ctx, folder, wave)
	if err != nil {
		return "", err
	}

	return path, keepPrivate(path)
}

func (e *Engine) say(ctx context.Context, input, wave, text, language string) error {
	var listed bytes.Buffer

	err := e.run(ctx, sayProgram, &listed, io.Discard, "-v", "?")
	if err != nil {
		return err
	}

	voice, found := pickVoice(listed.String(), language)
	if !found {
		return NoVoiceError{Language: languageName(language)}
	}

	err = writeText(input, text)
	if err != nil {
		return err
	}

	return e.run(
		ctx, sayProgram, io.Discard, io.Discard,
		"-f", input, "-o", wave, "--file-format=WAVE", "--data-format=LEI16@22050", "-v", voice,
	)
}

func (e *Engine) espeak(ctx context.Context, input, wave, text, language string) error {
	code := espeakCode(language)

	var listed bytes.Buffer

	if languageCode.MatchString(code) {
		err := e.run(ctx, espeakProgram, &listed, io.Discard, "--voices="+code)
		if err != nil {
			return err
		}
	}

	if len(strings.Split(strings.TrimSpace(listed.String()), "\n")) <= voiceListHeaderLines {
		return NoVoiceError{Language: languageName(language)}
	}

	err := writeText(input, text)
	if err != nil {
		return err
	}

	return e.run(
		ctx, espeakProgram, io.Discard, io.Discard, "-v", code, "-f", input, "-w", wave,
	)
}

func writeText(path, text string) error {
	err := os.WriteFile(path, []byte(withoutSpeechCommands(text)), fileMode)
	if err != nil {
		return fmt.Errorf("write the text to speak: %w", err)
	}

	return nil
}

func withoutSpeechCommands(text string) string {
	for strings.Contains(text, "[[") || strings.Contains(text, "]]") {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "[[", "["), "]]", "]")
	}

	return text
}

func pickVoice(list, language string) (string, bool) {
	wanted := language
	if wanted == "no" {
		wanted = "nb"
	}

	var voices []string

	for line := range strings.SplitSeq(list, "\n") {
		match := sayVoiceLine.FindStringSubmatch(line)
		if match != nil && match[2] == wanted {
			voices = append(voices, match[1])
		}
	}

	if len(voices) == 0 {
		return "", false
	}

	if wanted == "en" {
		for _, preferred := range []string{"Samantha", "Daniel"} {
			if slices.Contains(voices, preferred) {
				return preferred, true
			}
		}
	}

	plain := slices.IndexFunc(voices, func(name string) bool { return !strings.Contains(name, "(") })

	return voices[max(plain, 0)], true
}

func espeakCode(language string) string {
	switch language {
	case "zh":
		return "cmn"
	case "no":
		return "nb"
	case "jw":
		return "jv"
	}

	return language
}

func (e *Engine) compress(ctx context.Context, folder, wave string) (string, error) {
	opus := filepath.Join(folder, "voice.ogg")

	err := e.run(
		ctx, ffmpegProgram, io.Discard, io.Discard,
		"-nostdin", "-loglevel", "error", "-y", "-i", wave,
		"-c:a", "libopus", "-b:a", "32k", "-ar", "48000", "-ac", "1", opus,
	)
	if err == nil {
		return opus, nil
	}

	if e.system != macOS || ctx.Err() != nil {
		return "", err
	}

	aac := filepath.Join(folder, "voice.m4a")

	err = e.run(
		ctx, convertProgram, io.Discard, io.Discard,
		"-f", "m4af", "-d", "aac", "-b", "64000", wave, aac,
	)
	if err != nil {
		return "", err
	}

	return aac, nil
}
