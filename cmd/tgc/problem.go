package main

import (
	"errors"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

type problem struct {
	reason         string
	fix            string
	terminalNotice error
	secretsUnread  bool
}

func (p problem) advice() string {
	return p.reason + ". " + p.fix + "."
}

func (p problem) text() string {
	return stoppedFor(p.advice())
}

func stoppedFor(advice string) string {
	return "tgc stopped: " + advice
}

func backgroundProblem(err error) (problem, bool) {
	if errors.Is(err, errRunning) {
		return problem{
			reason:         "another tgc already runs",
			fix:            "Stop it, then run tgc start",
			terminalNotice: nil,
			secretsUnread:  false,
		}, true
	}

	return ownerProblem(err)
}

func ownerProblem(err error) (problem, bool) {
	var setting store.SettingError

	switch {
	case errors.Is(err, errNotSetUp):
		return problem{
			reason: "tgc is not set up", fix: "Run tgc setup first", terminalNotice: nil,
			secretsUnread: false,
		}, true
	case errors.Is(err, provision.ErrSignInEnded):
		return problem{
			reason: "Telegram ended the sign-in of tgc", fix: "Run tgc setup again", terminalNotice: nil,
			secretsUnread: false,
		}, true
	case errors.Is(err, bot.ErrTokenRefused):
		return problem{
			reason:         "Telegram refuses the bot token",
			fix:            "Run tgc setup again",
			terminalNotice: errToken,
			secretsUnread:  false,
		}, true
	case errors.Is(err, bot.ErrUpdatesTaken):
		return problem{
			reason:         "another program reads the updates of the bot",
			fix:            "Stop that program, then run tgc start",
			terminalNotice: errTaken,
			secretsUnread:  false,
		}, true
	case errors.As(err, &setting):
		return problem{
			reason:         "the settings file has a bad value: " + setting.Detail,
			fix:            "Fix the settings file, then run tgc start",
			terminalNotice: nil,
			secretsUnread:  false,
		}, true
	case errors.Is(err, secret.ErrStillLocked):
		return problem{
			reason:         "the secret store is locked",
			fix:            "Unlock it, then run tgc start",
			terminalNotice: nil,
			secretsUnread:  true,
		}, true
	case errors.Is(err, secret.ErrRefused):
		return problem{
			reason:         "the read of the stored secrets was refused",
			fix:            "Run tgc start, and on macOS click Always Allow",
			terminalNotice: nil,
			secretsUnread:  true,
		}, true
	case errors.Is(err, errNoAPIID):
		return problem{
			reason:         "the app id and hash are missing",
			fix:            "Run tgc setup again in a terminal where TGC_API_ID and TGC_API_HASH are set",
			terminalNotice: nil,
			secretsUnread:  false,
		}, true
	}

	return problem{reason: "", fix: "", terminalNotice: nil, secretsUnread: false}, false
}
