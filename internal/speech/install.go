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

func (e *Engine) MissingPrograms() Missing {
	var missing Missing

	if !e.has(whisperProgram) {
		missing.Messages = append(missing.Messages, whisperProgram)
	}

	converts := e.has(ffmpegProgram) || e.system == macOS && e.has(convertProgram)
	if !converts {
		missing.Messages = append(missing.Messages, ffmpegProgram)
	}

	if e.system != macOS {
		if !e.has(espeakProgram) {
			missing.Answers = append(missing.Answers, espeakProgram)
		}

		if !converts {
			missing.Answers = append(missing.Answers, ffmpegProgram)
		}
	}

	return missing
}

func (e *Engine) ShouldInstallWhisper() bool {
	return e.system == macOS && !e.has(whisperProgram) && e.has(brewProgram)
}

func (e *Engine) InstallWhisper(ctx context.Context, stdout, stderr io.Writer) error {
	return e.run(ctx, brewProgram, stdout, stderr, "install", "whisper.cpp")
}

func (e *Engine) CheckDetector(ctx context.Context) error {
	var help bytes.Buffer

	err := e.run(ctx, whisperProgram, &help, &help, "--help")
	if err != nil {
		return err
	}

	if !strings.Contains(help.String(), "--vad") {
		return errNoDetector
	}

	return nil
}
