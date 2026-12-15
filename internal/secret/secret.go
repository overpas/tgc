package secret

import "errors"

const (
	AccountSession = "account-session"
	BotToken       = "bot-token"
)

var (
	ErrNoStore = errors.New("no secret store answers")
	ErrLocked  = errors.New("the secret store stays locked")
)

func Get(name string) ([]byte, bool, error) {
	return new(Store).Get(name)
}

func Set(name string, value []byte) error {
	return new(Store).Set(name, value)
}

func Delete(name string) error {
	return new(Store).Delete(name)
}

func Check() error {
	return new(Store).Check()
}
