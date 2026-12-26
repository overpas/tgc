package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/overpas/tgc/internal/speech"
	"github.com/overpas/tgc/internal/store"
)

const (
	voiceUsage         = "Use tgc voice, tgc voice on or tgc voice off."
	voiceOnText        = "Voice messages are on."
	voiceOffStateText  = "Voice messages are off. Turn them on with tgc voice on."
	voiceTurnedOffText = "Voice messages are off, and the speech model is deleted. " +
		"The programs stay on this computer."
	voiceLaterText   = "Turn them on later with tgc voice on."
	voiceRetryText   = "Run tgc voice on to try again."
	voiceQuestion    = "Turn on voice messages? [y/N] "
	bytesInMegabyte  = 1_000_000
	wholePercent     = 100
	missingModelText = "Missing: the speech model."
)

type speechEngine interface {
	Choice() (speech.Choice, error)
	SaveChoice(on bool) error
	MissingPrograms() speech.Missing
	ShouldInstallWhisper() bool
	InstallWhisper(ctx context.Context, stdout, stderr io.Writer) error
	CheckDetector(ctx context.Context) error
	DownloadSize() int64
	ModelsPresent() bool
	Download(ctx context.Context, report func(done, total int64)) error
	RemoveModels() error
}

func voice(ctx context.Context, term terminal, args []string) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	engine := speech.New(dir.VoicePath())

	switch {
	case len(args) == 0:
		return showVoice(term, engine)
	case len(args) == 1 && args[0] == "on":
		return voiceOn(ctx, term, engine)
	case len(args) == 1 && args[0] == "off":
		return voiceOff(term, engine)
	}

	return notice(voiceUsage)
}

func showVoice(term terminal, engine speechEngine) error {
	choice, err := engine.Choice()
	if err != nil {
		return fmt.Errorf("read the choice: %w", err)
	}

	lines := []string{voiceOffStateText}
	if choice.On {
		lines = []string{voiceOnText}
	}

	missing := engine.MissingPrograms()

	if len(missing.Messages) > 0 {
		lines = append(lines, "Missing: "+strings.Join(missing.Messages, ", ")+".")
	}

	if !engine.ModelsPresent() {
		lines = append(lines, missingModelText)
	}

	if len(missing.Answers) > 0 {
		lines = append(lines, "Missing for voice answers: "+strings.Join(missing.Answers, ", ")+".")
	}

	return say(term, strings.Join(lines, "\n"))
}

func modelSize(engine speechEngine) string {
	return fmt.Sprintf("about %d MB", (engine.DownloadSize()+bytesInMegabyte/2)/bytesInMegabyte)
}

func voiceReady(ctx context.Context, engine speechEngine) bool {
	choice, err := engine.Choice()

	return err == nil && choice.On && len(engine.MissingPrograms().Messages) == 0 &&
		engine.ModelsPresent() && engine.CheckDetector(ctx) == nil
}

func voiceOn(ctx context.Context, term terminal, engine speechEngine) error {
	if voiceReady(ctx, engine) {
		return say(term, voiceOnText)
	}

	err := installPrograms(ctx, term, engine)
	if err != nil {
		return err
	}

	err = engine.CheckDetector(ctx)
	if err != nil {
		return fmt.Errorf("check whisper.cpp: %w", err)
	}

	err = downloadModels(ctx, term, engine)
	if err != nil {
		return err
	}

	err = engine.SaveChoice(true)
	if err != nil {
		return fmt.Errorf("turn voice messages on: %w", err)
	}

	lines := []string{voiceOnText}

	missing := engine.MissingPrograms()
	if len(missing.Answers) > 0 {
		lines = append(lines, "Voice answers also need: "+strings.Join(missing.Answers, ", ")+". "+
			voiceInstallHint)
	}

	return say(term, strings.Join(lines, "\n"))
}

func installPrograms(ctx context.Context, term terminal, engine speechEngine) error {
	if engine.ShouldInstallWhisper() {
		err := say(term, "tgc installs whisper.cpp with Homebrew.")
		if err != nil {
			return err
		}

		err = engine.InstallWhisper(ctx, term.stdout, term.stderr)
		if err != nil {
			return fmt.Errorf("homebrew could not install whisper.cpp: %w", err)
		}
	}

	missing := engine.MissingPrograms()
	if len(missing.Messages) == 0 {
		return nil
	}

	return notice("Install these programs, then run tgc voice on again: " +
		strings.Join(missing.Messages, ", ") + ". " + voiceInstallHint)
}

func downloadModels(ctx context.Context, term terminal, engine speechEngine) error {
	if !engine.ModelsPresent() {
		err := say(term, "tgc downloads the speech model, "+modelSize(engine)+".")
		if err != nil {
			return err
		}
	}

	shown := -1
	live := term.outputsToTerminal()

	err := engine.Download(ctx, func(done, total int64) {
		percent := int(done * wholePercent / max(total, 1))
		if live && percent != shown {
			shown = percent
			_, _ = fmt.Fprintf(term.stdout, "\rDownloaded %d%%", percent)
		}
	})

	if shown >= 0 {
		_, _ = fmt.Fprintln(term.stdout)
	}

	if err != nil {
		return fmt.Errorf("tgc could not download the speech model: %w", err)
	}

	return nil
}

func voiceOff(term terminal, engine speechEngine) error {
	err := engine.SaveChoice(false)
	if err != nil {
		return fmt.Errorf("turn voice messages off: %w", err)
	}

	err = engine.RemoveModels()
	if err != nil {
		return fmt.Errorf("turn voice messages off: %w", err)
	}

	return say(term, voiceTurnedOffText)
}

func offerVoice(ctx context.Context, term terminal, engine speechEngine) error {
	choice, err := engine.Choice()
	if err != nil {
		_, _ = fmt.Fprintf(term.stderr, "%v. %s\n", err, voiceRetryText)

		return nil
	}

	if choice.Asked {
		return nil
	}

	_, err = fmt.Fprintf(
		term.stdout, "\nVoice messages: you speak a prompt in Telegram, and this computer turns "+
			"it into words.\n%s, %s.\n%s", voiceOfferInstall, modelSize(engine), voiceQuestion,
	)
	if err != nil {
		return fmt.Errorf("write the question: %w", err)
	}

	answer, ended, err := term.readAnswer(ctx)
	if err != nil {
		return err
	}

	if ended {
		return nil
	}

	err = engine.SaveChoice(false)

	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		if err != nil {
			_, _ = fmt.Fprintf(term.stderr, "%v\n", err)
		}

		return say(term, voiceLaterText)
	}

	if err == nil {
		err = voiceOn(ctx, term, engine)
	}

	if err != nil {
		_, _ = fmt.Fprintf(term.stderr, "%v\n%s\n", err, voiceRetryText)
	}

	return nil
}
