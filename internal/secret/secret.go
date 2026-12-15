package secret

import "errors"

const (
	AccountSession = "account-session"
	BotToken       = "bot-token"
)

var ErrNoStore = errors.New("no secret store answers")
