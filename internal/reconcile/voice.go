package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/speech"
)

const (
	voiceOffText   = "Voice messages are not turned on. Run tgc voice on, on the computer."
	noWordsText    = "I heard no words in the voice message. It did not reach the session."
	heardPrefix    = "Heard: "
	cutCaption     = "The rest is in the text."
	noLanguageText = "the speech program found no language"
)

type speechEngine interface {
	On() bool
	Transcribe(
		ctx context.Context, fetch func(ctx context.Context, destination io.Writer) error,
	) (speech.Transcript, error)
	Synthesize(ctx context.Context, text, language string) (speech.Recording, error)
}

func spokenPrompt(caption, words, language string) sessionPrompt {
	return sessionPrompt{
		text: joinCaption(caption, words), ownText: words,
		origin: speechOrigin{spoken: true, language: language},
	}
}

func isVoiceMessage(group []bot.Message) bool {
	attachments := group[0].Attachments

	return len(attachments) > 0 && attachments[0].Kind == bot.AttachmentVoice
}

func (l *loop) speechOn() bool {
	return l.options.SpeechEngine != nil && l.options.SpeechEngine.On()
}

func (l *loop) deliverVoice(
	ctx context.Context, topic topicKey, work *fileTopic, transcript speech.Transcript,
	failure string,
) {
	l.deliverFetched(ctx, topic, work, failure, func() {}, func(route promptRoute) {
		l.sendNotice(topic, heardPrefix+transcript.Text)

		route.deliver(spokenPrompt(
			strings.TrimSpace(work.group[0].Caption), transcript.Text, transcript.Language,
		))
	})
}

func (l *loop) listen(ctx context.Context, item fileItem) (speech.Transcript, string) {
	var (
		none        speech.Transcript
		downloadErr error
	)

	transcript, err := l.options.SpeechEngine.Transcribe(
		ctx, func(ctx context.Context, destination io.Writer) error {
			downloadErr = l.options.Bot.Download(
				ctx, item.attachment.FileID, downloadLimit, destination,
			)
			if downloadErr != nil {
				return fmt.Errorf("download the recording: %w", downloadErr)
			}

			return nil
		},
	)

	transcript.Text = strings.TrimSpace(strings.TrimLeft(transcript.Text, "/ \t\r\n"))

	switch {
	case errors.Is(downloadErr, bot.ErrFileTooLarge):
		return none, tooLargeText(item.name)
	case downloadErr != nil:
		return none, failedVoiceText(downloadErr)
	case errors.Is(err, speech.ErrNoWords):
		return none, noWordsText
	case err != nil:
		return none, failedVoiceText(err)
	case transcript.Text == "":
		return none, noWordsText
	}

	return transcript, ""
}

func failedVoiceText(reason error) string {
	return "The voice message did not reach the session: " + reason.Error() + "."
}

func (l *loop) speakAnswer(
	ctx context.Context, topic topicKey, origin speechOrigin, answer string,
) {
	if !origin.spoken || !l.settings.inUse.VoiceAnswers || !l.speechOn() {
		return
	}

	text, cut := bot.SpeakableText(answer)
	if text == "" {
		return
	}

	if origin.language == "" {
		l.sendNotice(topic, failedAnswerText(noLanguageText))

		return
	}

	caption := ""
	if cut {
		caption = cutCaption
	}

	l.mediaWork.Go(func() {
		recording, failure := l.synthesize(ctx, text, origin.language)

		if l.stopping(ctx) {
			if failure == "" {
				recording.Discard()
			}

			return
		}

		if failure != "" {
			l.sendNotice(topic, failure)

			return
		}

		l.sendRecording(topic, recording, caption)
	})
}

func (l *loop) stopping(ctx context.Context) bool {
	select {
	case <-l.quit:
		return true
	default:
		return ctx.Err() != nil
	}
}

func (l *loop) synthesize(
	ctx context.Context, text, language string,
) (speech.Recording, string) {
	speaking, cancel := context.WithCancel(ctx)

	var watching sync.WaitGroup

	defer watching.Wait()
	defer cancel()

	watching.Go(func() {
		select {
		case <-l.quit:
			cancel()
		case <-speaking.Done():
		}
	})

	none := speech.Recording{Path: "", Discard: nil}

	recording, err := l.options.SpeechEngine.Synthesize(speaking, text, language)
	missing, noVoice := errors.AsType[speech.NoVoiceError](err)

	switch {
	case noVoice:
		return none, "The computer has no voice for " + missing.Language +
			", so this answer is only text."
	case err != nil:
		return none, failedAnswerText(err.Error())
	}

	return recording, ""
}

func failedAnswerText(reason string) string {
	return "The voice answer failed: " + reason + "."
}

func (l *loop) sendRecording(topic topicKey, recording speech.Recording, caption string) {
	err := l.sends.SendVoice(
		topic.chatID, topic.threadID, recording.Path, caption, time.Now().Add(sendDeadline),
		func(sendErr error) {
			recording.Discard()

			if sendErr != nil {
				l.sendNotice(topic, failedAnswerText(sendErr.Error()))
			}
		},
	)
	if err != nil {
		recording.Discard()
		l.reportf("Cannot send a voice message: %v", err)
	}
}
