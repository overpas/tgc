package main

import (
	"errors"
	"fmt"

	"github.com/overpas/tgc/internal/secret"
)

func readSecret(secrets *secret.Store, name string) ([]byte, bool, error) {
	data, found, err := secrets.Get(name)
	if err != nil {
		return nil, false, fmt.Errorf("read the stored secrets: %w", err)
	}

	return data, found, nil
}

func storedSecrets(secrets *secret.Store) (bool, bool, error) {
	_, signedIn, err := readSecret(secrets, secret.AccountSession)
	if err != nil {
		return false, false, err
	}

	_, token, err := readSecret(secrets, secret.BotToken)
	if err != nil {
		return false, false, err
	}

	return signedIn, token, nil
}

func deleteSecrets(secrets *secret.Store) error {
	err := errors.Join(secrets.Delete(secret.AccountSession), secrets.Delete(secret.BotToken))
	if err != nil {
		return fmt.Errorf("delete the stored secrets: %w", err)
	}

	return nil
}
