package secret

import "errors"

const (
	AccountSession = "account-session"
	BotToken       = "bot-token"
)

var (
	ErrNoStore     = errors.New("no secret store answers")
	ErrStillLocked = errors.New("the secret store stays locked")
	ErrRefused     = errors.New("the read of the secret was refused")
)
