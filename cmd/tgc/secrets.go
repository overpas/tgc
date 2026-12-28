package main

import (
	"errors"
	"fmt"

	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

func readSecret(secrets *secret.Store, name string) ([]byte, bool, error) {
	data, found, err := secrets.Get(name)
	if err != nil {
		return nil, false, fmt.Errorf("read the stored secrets: %w", err)
	}

	return data, found, nil
}

func readSecrets(secrets *secret.Store) (string, []byte, error) {
	token, tokenFound, err := readSecret(secrets, secret.BotToken)
	if err != nil {
		return "", nil, err
	}

	signIn, signInFound, err := readSecret(secrets, secret.AccountSession)
	if err != nil {
		return "", nil, err
	}

	if !tokenFound || !signInFound {
		return "", nil, errNotSetUp
	}

	return string(token), signIn, nil
}

func hasSecret(secrets *secret.Store, name string) (bool, error) {
	found, err := secrets.Has(name)
	if err != nil {
		return false, fmt.Errorf("look for the stored secrets: %w", err)
	}

	return found, nil
}

func storedSecrets(secrets *secret.Store) (bool, bool, error) {
	signedIn, err := hasSecret(secrets, secret.AccountSession)
	if err != nil {
		return false, false, err
	}

	token, err := hasSecret(secrets, secret.BotToken)
	if err != nil {
		return false, false, err
	}

	return signedIn, token, nil
}

func checkSetUp(secrets *secret.Store, dir store.Dir) error {
	_, err := setUpState(dir)
	if err != nil {
		return err
	}

	signedIn, token, err := storedSecrets(secrets)
	if err != nil {
		return err
	}

	if !token || !signedIn {
		return errNotSetUp
	}

	return nil
}

func deleteSecrets(secrets *secret.Store) error {
	err := errors.Join(secrets.Delete(secret.AccountSession), secrets.Delete(secret.BotToken))
	if err != nil {
		return fmt.Errorf("delete the stored secrets: %w", err)
	}

	return nil
}
