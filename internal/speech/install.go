package speech

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
)

var errNoDetector = errors.New("whisper.cpp is too old: update it, it has no speech detector")

type Missing struct {
	Messages []string
	Answers  []string
}

func (t *Engine) MissingPrograms() Missing {
	var missing Missing

	if !t.has(whisperProgram) {
		missing.Messages = append(missing.Messages, whisperProgram)
	}

	converts := t.has(ffmpegProgram) || t.system == macOS && t.has(convertProgram)
	if !converts {
		missing.Messages = append(missing.Messages, ffmpegProgram)
	}

	if t.system != macOS {
		if !t.has(espeakProgram) {
			missing.Answers = append(missing.Answers, espeakProgram)
		}

		if !converts {
			missing.Answers = append(missing.Answers, ffmpegProgram)
		}
	}

	return missing
}

func (t *Engine) ShouldInstallWhisper() bool {
	return t.system == macOS && !t.has(whisperProgram) && t.has(brewProgram)
}

func (t *Engine) InstallWhisper(ctx context.Context, stdout, stderr io.Writer) error {
	return t.run(ctx, brewProgram, stdout, stderr, "install", "whisper.cpp")
}

func (t *Engine) CheckDetector(ctx context.Context) error {
	var help bytes.Buffer

	err := t.run(ctx, whisperProgram, &help, &help, "--help")
	if err != nil {
		return err
	}

	if !strings.Contains(help.String(), "--vad") {
		return errNoDetector
	}

	return nil
}
