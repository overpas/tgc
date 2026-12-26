package main

import (
	"context"
	"fmt"
	"io"
	"os"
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

func voice(ctx context.Context, term terminal, args []string) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	parts := speech.New(dir.VoicePath())

	switch {
	case len(args) == 0:
		return showVoice(term, parts)
	case len(args) == 1 && args[0] == "on":
		return voiceOn(ctx, term, parts)
	case len(args) == 1 && args[0] == "off":
		return voiceOff(term, parts)
	}

	return notice(voiceUsage)
}

func showVoice(term terminal, parts *speech.Toolkit) error {
	choice, err := parts.Choice()
	if err != nil {
		return fmt.Errorf("read the choice: %w", err)
	}

	lines := []string{voiceOffStateText}
	if choice.On {
		lines = []string{voiceOnText}
	}

	missing := parts.MissingPrograms()

	if len(missing.Messages) > 0 {
		lines = append(lines, "Missing: "+strings.Join(missing.Messages, ", ")+".")
	}

	if !parts.ModelsPresent() {
		lines = append(lines, missingModelText)
	}

	if len(missing.Answers) > 0 {
		lines = append(lines, "Missing for voice answers: "+strings.Join(missing.Answers, ", ")+".")
	}

	return say(term, strings.Join(lines, "\n"))
}

func modelSize(parts *speech.Toolkit) string {
	return fmt.Sprintf("about %d MB", (parts.DownloadSize()+bytesInMegabyte/2)/bytesInMegabyte)
}

func voiceReady(ctx context.Context, parts *speech.Toolkit) bool {
	choice, err := parts.Choice()

	return err == nil && choice.On && len(parts.MissingPrograms().Messages) == 0 &&
		parts.ModelsPresent() && parts.CheckDetector(ctx) == nil
}

func voiceOn(ctx context.Context, term terminal, parts *speech.Toolkit) error {
	if voiceReady(ctx, parts) {
		return say(term, voiceOnText)
	}

	err := installPrograms(ctx, term, parts)
	if err != nil {
		return err
	}

	err = parts.CheckDetector(ctx)
	if err != nil {
		return fmt.Errorf("check whisper.cpp: %w", err)
	}

	err = downloadModels(ctx, term, parts)
	if err != nil {
		return err
	}

	err = parts.SaveChoice(speech.Choice{Asked: true, On: true})
	if err != nil {
		return fmt.Errorf("turn voice messages on: %w", err)
	}

	lines := []string{voiceOnText}

	missing := parts.MissingPrograms()
	if len(missing.Answers) > 0 {
		lines = append(lines, "Voice answers also need: "+strings.Join(missing.Answers, ", ")+". "+
			voiceInstallHint)
	}

	return say(term, strings.Join(lines, "\n"))
}

func installPrograms(ctx context.Context, term terminal, parts *speech.Toolkit) error {
	if parts.CanInstall() {
		err := say(term, "tgc installs whisper.cpp with Homebrew.")
		if err != nil {
			return err
		}

		err = parts.Install(ctx, term.stdout, term.stderr)
		if err != nil {
			return fmt.Errorf("homebrew could not install whisper.cpp: %w", err)
		}
	}

	missing := parts.MissingPrograms()
	if len(missing.Messages) == 0 {
		return nil
	}

	return notice("Install these programs, then run tgc voice on again: " +
		strings.Join(missing.Messages, ", ") + ". " + voiceInstallHint)
}

func downloadModels(ctx context.Context, term terminal, parts *speech.Toolkit) error {
	if !parts.ModelsPresent() {
		err := say(term, "tgc downloads the speech model, "+modelSize(parts)+".")
		if err != nil {
			return err
		}
	}

	shown := -1
	live := writesToTerminal(term.stdout)

	err := parts.Download(ctx, func(done, total int64) {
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

func writesToTerminal(writer io.Writer) bool {
	file, isFile := writer.(*os.File)
	if !isFile {
		return false
	}

	info, err := file.Stat()

	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func voiceOff(term terminal, parts *speech.Toolkit) error {
	err := parts.SaveChoice(speech.Choice{Asked: true, On: false})
	if err != nil {
		return fmt.Errorf("turn voice messages off: %w", err)
	}

	err = parts.RemoveModels()
	if err != nil {
		return fmt.Errorf("turn voice messages off: %w", err)
	}

	return say(term, voiceTurnedOffText)
}

func offerVoice(ctx context.Context, term terminal, parts *speech.Toolkit) error {
	choice, err := parts.Choice()
	if err != nil {
		_, _ = fmt.Fprintf(term.stderr, "%v. %s\n", err, voiceRetryText)

		return nil
	}

	if choice.Asked || choice.On {
		return nil
	}

	_, err = fmt.Fprintf(
		term.stdout, "\nVoice messages: you speak a prompt in Telegram, and this computer turns "+
			"it into words.\n%s, %s.\n%s", voiceOfferInstall, modelSize(parts), voiceQuestion,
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

	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		err = parts.SaveChoice(speech.Choice{Asked: true, On: false})
		if err != nil {
			_, _ = fmt.Fprintf(term.stderr, "%v\n", err)
		}

		return say(term, voiceLaterText)
	}

	err = parts.SaveChoice(speech.Choice{Asked: true, On: false})
	if err == nil {
		err = voiceOn(ctx, term, parts)
	}

	if err != nil {
		_, _ = fmt.Fprintf(term.stderr, "%v\n%s\n", err, voiceRetryText)
	}

	return nil
}
