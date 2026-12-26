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
	voiceOffText = "Voice messages are not turned on. Run tgc voice on, on the computer."
	noWordsText  = "I heard no words in the voice message. It did not reach the session."
	heardPrefix  = "Heard: "
	cutCaption   = "The rest is in the text."
)

type speechParts interface {
	On() bool
	Transcribe(
		ctx context.Context, fetch func(ctx context.Context, destination io.Writer) error,
	) (speech.Transcript, error)
	Synthesize(ctx context.Context, text, language string) (speech.Recording, error)
}

type sessionPrompt struct {
	text     string
	title    string
	language string
}

func plainPrompt(text string) sessionPrompt {
	return sessionPrompt{text: text, title: "", language: ""}
}

func spokenPrompt(caption, words, language string) sessionPrompt {
	text := words

	switch {
	case caption == "":
	case strings.HasPrefix(caption, "/"):
		text = words + "\n" + caption
	default:
		text = caption + "\n" + words
	}

	return sessionPrompt{text: text, title: words, language: language}
}

func isVoiceMessage(group []bot.Message) bool {
	attachments := group[0].Attachments

	return len(attachments) > 0 && attachments[0].Kind == bot.AttachmentVoice
}

func (l *loop) speechOn() bool {
	return l.options.Speech != nil && l.options.Speech.On()
}

func (l *loop) processVoice(ctx context.Context, topic topicKey, work *fileTopic) {
	if !l.speechOn() {
		l.sendNotice(topic, voiceOffText)
		l.finishFiles(ctx, topic, work)

		return
	}

	items := planFiles(work.group)

	refusal := refusalOf(items)
	if refusal != "" {
		l.sendNotice(topic, refusal)
		l.finishFiles(ctx, topic, work)

		return
	}

	route := l.promptRoute(ctx, topic, work.group[0].ID)
	if route.deliver == nil {
		l.refuse(topic, route)
		l.finishFiles(ctx, topic, work)

		return
	}

	listening, cancel := context.WithCancel(ctx)
	work.cancel = cancel
	item := items[0]

	l.downloads.Go(func() {
		defer cancel()

		transcript, failure := l.listen(listening, item)

		l.post(func() { l.deliverVoice(ctx, topic, work, transcript, failure) })
	})
}

func (l *loop) listen(ctx context.Context, item fileItem) (speech.Transcript, string) {
	var (
		none        speech.Transcript
		downloadErr error
	)

	transcript, err := l.options.Speech.Transcribe(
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

	switch {
	case errors.Is(downloadErr, bot.ErrFileTooLarge):
		return none, tooLargeText(item.name)
	case downloadErr != nil:
		return none, failedVoiceText(downloadErr)
	case errors.Is(err, speech.ErrNoWords):
		return none, noWordsText
	case err != nil:
		return none, failedVoiceText(err)
	}

	return transcript, ""
}

func failedVoiceText(reason error) string {
	return "The voice message did not reach the session: " + reason.Error() + "."
}

func (l *loop) deliverVoice(
	ctx context.Context, topic topicKey, work *fileTopic, transcript speech.Transcript,
	failure string,
) {
	defer l.finishFiles(ctx, topic, work)

	words := strings.TrimSpace(strings.TrimLeft(transcript.Text, "/ \t\r\n"))
	if failure == "" && words == "" {
		failure = noWordsText
	}

	if failure != "" {
		l.sendNotice(topic, failure)

		return
	}

	first := work.group[0]

	route := l.promptRoute(ctx, topic, first.ID)
	if route.deliver == nil {
		l.refuse(topic, route)

		return
	}

	l.sendNotice(topic, heardPrefix+words)

	prompt := spokenPrompt(strings.TrimSpace(first.Caption), words, transcript.Language)

	if route.kind == routeDesk && l.answerWithText(l.desks.sessions[route.session.ID], prompt.text) {
		return
	}

	route.deliver(prompt)
}

func (l *loop) speakAnswer(ctx context.Context, topic topicKey, language, answer string) {
	if language == "" || !l.settings.inUse.VoiceAnswers || !l.speechOn() {
		return
	}

	text, cut := bot.SpeakableText(answer)
	if text == "" {
		return
	}

	caption := ""
	if cut {
		caption = cutCaption
	}

	l.downloads.Go(func() {
		recording, err := l.synthesize(ctx, text, language)

		select {
		case <-l.quit:
			if err == nil {
				recording.Discard()
			}

			return
		default:
		}

		if err != nil {
			l.sendNotice(topic, voiceFailureText(err))

			return
		}

		l.sendRecording(topic, recording, caption)
	})
}

func (l *loop) synthesize(
	ctx context.Context, text, language string,
) (speech.Recording, error) {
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

	recording, err := l.options.Speech.Synthesize(speaking, text, language)
	if err != nil {
		return speech.Recording{}, fmt.Errorf("make the voice: %w", err)
	}

	return recording, nil
}

func voiceFailureText(reason error) string {
	missing, noVoice := errors.AsType[speech.NoVoiceError](reason)
	if noVoice {
		return "The computer has no voice for " + missing.Language +
			", so this answer is only text."
	}

	cause := errors.Unwrap(reason)
	if cause == nil {
		cause = reason
	}

	return "The voice answer failed: " + cause.Error() + "."
}

func (l *loop) sendRecording(topic topicKey, recording speech.Recording, caption string) {
	err := l.sends.SendVoice(
		topic.chatID, topic.threadID, recording.Path, caption, time.Now().Add(sendDeadline),
		func(sendErr error) {
			recording.Discard()

			if sendErr != nil {
				l.sendNotice(topic, "The voice answer failed: "+sendErr.Error()+".")
			}
		},
	)
	if err != nil {
		recording.Discard()
		l.reportf("Cannot send a voice message: %v", err)
	}
}
