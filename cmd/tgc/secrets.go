package main

import (
	"errors"
	"fmt"

	"github.com/overpas/tgc/internal/secret"
)

func readSecret(name string) ([]byte, bool, error) {
	data, found, err := secret.Get(name)
	if err != nil {
		return nil, false, fmt.Errorf("read the stored secrets: %w", err)
	}

	return data, found, nil
}

func storedSecrets() (bool, bool, error) {
	_, signedIn, err := readSecret(secret.AccountSession)
	if err != nil {
		return false, false, err
	}

	_, token, err := readSecret(secret.BotToken)
	if err != nil {
		return false, false, err
	}

	return signedIn, token, nil
}

func deleteSecrets() error {
	err := errors.Join(secret.Delete(secret.AccountSession), secret.Delete(secret.BotToken))
	if err != nil {
		return fmt.Errorf("delete the stored secrets: %w", err)
	}

	return nil
}
