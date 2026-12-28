//go:build darwin && !standin

package secret

import (
	"errors"
	"fmt"

	"github.com/keybase/go-keychain"
)

const service = "tgc"

type Store struct{}

func (store *Store) Set(name string, value []byte) error {
	err := store.Delete(name)
	if err != nil {
		return err
	}

	item := keychain.NewItem()
	item.SetSecClass(keychain.SecClassGenericPassword)
	item.SetService(service)
	item.SetAccount(name)
	item.SetData(value)
	item.SetSynchronizable(keychain.SynchronizableNo)
	item.SetAccessible(keychain.AccessibleWhenUnlockedThisDeviceOnly)

	err = keychain.AddItem(item)
	if err != nil {
		return fmt.Errorf("store %s in the keychain: %w", name, err)
	}

	return nil
}

func (*Store) Get(name string) ([]byte, bool, error) {
	data, err := keychain.GetGenericPassword(service, name, "", "")
	if errors.Is(err, keychain.ErrorUserCanceled) || errors.Is(err, keychain.ErrorAuthFailed) {
		return nil, false, fmt.Errorf("read %s from the keychain: %w: %w", name, ErrRefused, err)
	}

	if err != nil {
		return nil, false, fmt.Errorf("read %s from the keychain: %w", name, err)
	}

	return data, data != nil, nil
}

func (*Store) Has(name string) (bool, error) {
	query := keychain.NewItem()
	query.SetSecClass(keychain.SecClassGenericPassword)
	query.SetService(service)
	query.SetAccount(name)
	query.SetMatchLimit(keychain.MatchLimitOne)
	query.SetReturnAttributes(true)

	results, err := keychain.QueryItem(query)
	if err != nil {
		return false, fmt.Errorf("look for %s in the keychain: %w", name, err)
	}

	return len(results) > 0, nil
}

func (*Store) Delete(name string) error {
	err := keychain.DeleteGenericPasswordItem(service, name)
	if err != nil && !errors.Is(err, keychain.ErrorItemNotFound) {
		return fmt.Errorf("delete %s from the keychain: %w", name, err)
	}

	return nil
}

func (*Store) Check() error {
	return nil
}
