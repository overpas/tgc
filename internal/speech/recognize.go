package speech

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var soundNote = regexp.MustCompile(`^(\s*(\[[^\]]*\]|\([^)]*\)|\*[^*]*\*|[♪♫]+))+\s*$`)

type Transcript struct {
	Text     string
	Language string
}

type whisperOutput struct {
	Result struct {
		Language string `json:"language"`
	} `json:"result"`
	Transcription []struct {
		Text string `json:"text"`
	} `json:"transcription"`
}

func (e *Engine) Transcribe(
	ctx context.Context, fetch func(ctx context.Context, destination io.Writer) error,
) (Transcript, error) {
	folder, err := e.newWorkFolder()
	if err != nil {
		return Transcript{}, err
	}

	defer func() { _ = os.RemoveAll(folder) }()

	recording := filepath.Join(folder, "in.oga")

	err = saveRecording(ctx, recording, fetch)
	if err != nil {
		return Transcript{}, err
	}

	select {
	case e.busy <- struct{}{}:
	case <-ctx.Done():
		return Transcript{}, fmt.Errorf("wait for the speech program: %w", ctx.Err())
	}

	defer func() { <-e.busy }()

	limited, cancel := context.WithTimeout(ctx, workLimit)
	defer cancel()

	return e.recognize(limited, folder, recording)
}

func saveRecording(
	ctx context.Context, path string,
	fetch func(ctx context.Context, destination io.Writer) error,
) error {
	file, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if err != nil {
		return fmt.Errorf("make the file for the recording: %w", err)
	}

	err = fetch(ctx, file)
	closeErr := file.Close()

	if err != nil {
		return err
	}

	if closeErr != nil {
		return fmt.Errorf("write the recording: %w", closeErr)
	}

	return nil
}

func (e *Engine) recognize(ctx context.Context, folder, recording string) (Transcript, error) {
	if !e.has(whisperProgram) {
		return Transcript{}, missingProgramError{program: whisperProgram}
	}

	if !e.ModelsPresent() {
		return Transcript{}, errModelMissing
	}

	wave := filepath.Join(folder, "out.wav")

	err := e.convert(ctx, recording, wave)
	if err != nil {
		return Transcript{}, err
	}

	err = keepPrivate(wave)
	if err != nil {
		return Transcript{}, err
	}

	prefix := filepath.Join(folder, "out")

	err = e.run(
		ctx, whisperProgram, io.Discard, io.Discard,
		"-m", filepath.Join(e.folder, speechModelFile),
		"--vad", "--vad-model", filepath.Join(e.folder, detectorModelFile),
		"-f", wave, "-l", "auto", "-np", "-oj", "-of", prefix,
	)
	if err != nil {
		return Transcript{}, err
	}

	return readTranscript(prefix + ".json")
}

func (e *Engine) convert(ctx context.Context, recording, wave string) error {
	var failed error

	if e.system == macOS {
		failed = e.run(
			ctx, convertProgram, io.Discard, io.Discard,
			"-f", "WAVE", "-d", "LEI16@16000", "-c", "1", recording, wave,
		)
		if failed == nil || ctx.Err() != nil {
			return failed
		}
	}

	err := e.run(
		ctx, ffmpegProgram, io.Discard, io.Discard,
		"-nostdin", "-loglevel", "error", "-y", "-i", recording,
		"-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", wave,
	)

	if _, missing := errors.AsType[missingProgramError](err); missing && failed != nil {
		return fmt.Errorf("%w, and %w", failed, err)
	}

	return err
}

func readTranscript(path string) (Transcript, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return Transcript{}, fmt.Errorf("read the result of %s: %w", whisperProgram, err)
	}

	var output whisperOutput

	err = json.Unmarshal(data, &output)
	if err != nil {
		return Transcript{}, fmt.Errorf("parse the result of %s: %w", whisperProgram, err)
	}

	var words strings.Builder

	for _, segment := range output.Transcription {
		if !soundNote.MatchString(segment.Text) {
			words.WriteString(segment.Text)
		}
	}

	text := strings.Join(strings.Fields(words.String()), " ")
	if text == "" {
		return Transcript{}, ErrNoWords
	}

	return Transcript{Text: text, Language: output.Result.Language}, nil
}
