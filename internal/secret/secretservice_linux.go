//go:build linux && !standin

package secret

import (
	"errors"
	"fmt"

	"github.com/keybase/go-keychain/secretservice"
)

const (
	service     = "tgc"
	serviceKey  = "service"
	nameKey     = "name"
	lockedProp  = "org.freedesktop.Secret.Collection.Locked"
	labelPrefix = "tgc "
)

var (
	errLocked   = errors.New("the secret store stays locked")
	errNotBytes = errors.New("the secret store sent a secret that tgc cannot read")
)

type connection struct {
	service *secretservice.SecretService
	session *secretservice.Session
}

func connect() (*connection, error) {
	store, err := secretservice.NewService()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoStore, err)
	}

	session, err := store.OpenSession(secretservice.AuthenticationDHAES)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoStore, err)
	}

	locked, err := store.Obj(secretservice.DefaultCollection).GetProperty(lockedProp)
	if err != nil {
		store.CloseSession(session)

		return nil, fmt.Errorf("%w: the default collection is missing: %w", ErrNoStore, err)
	}

	isLocked, _ := locked.Value().(bool)
	if isLocked {
		paths, _ := store.SearchCollection(secretservice.DefaultCollection, nil)
		paths = append(paths[:0], secretservice.DefaultCollection)

		err = store.Unlock(paths)
		if err != nil {
			store.CloseSession(session)

			return nil, fmt.Errorf("%w: %w", errLocked, err)
		}
	}

	return &connection{service: store, session: session}, nil
}

func use(action func(*connection) error) error {
	link, err := connect()
	if err != nil {
		return err
	}

	defer link.service.CloseSession(link.session)

	return action(link)
}

func attributes(name string) secretservice.Attributes {
	return secretservice.Attributes{serviceKey: service, nameKey: name}
}

func Check() error {
	return use(func(*connection) error { return nil })
}

func Set(name string, value []byte) error {
	err := use(func(link *connection) error {
		wrapped, err := link.session.NewSecret(value)
		if err != nil {
			return fmt.Errorf("protect the secret: %w", err)
		}

		properties := secretservice.NewSecretProperties(labelPrefix+name, attributes(name))

		_, err = link.service.CreateItem(
			secretservice.DefaultCollection, properties, wrapped,
			secretservice.ReplaceBehaviorReplace,
		)
		if err != nil {
			return fmt.Errorf("create the item: %w", err)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("store %s in the secret store: %w", name, err)
	}

	return nil
}

func Get(name string) ([]byte, bool, error) {
	var data []byte

	found := false

	err := use(func(link *connection) error {
		items, err := link.service.SearchCollection(secretservice.DefaultCollection, attributes(name))
		if err != nil {
			return fmt.Errorf("search the items: %w", err)
		}

		if len(items) == 0 {
			return nil
		}

		data, err = link.service.GetSecret(items[0], *link.session)
		if err != nil {
			return fmt.Errorf("read the item: %w", err)
		}

		if data == nil {
			return errNotBytes
		}

		found = true

		return nil
	})
	if err != nil {
		return nil, false, fmt.Errorf("read %s from the secret store: %w", name, err)
	}

	return data, found, nil
}

func Delete(name string) error {
	err := use(func(link *connection) error {
		items, err := link.service.SearchCollection(secretservice.DefaultCollection, attributes(name))
		if err != nil {
			return fmt.Errorf("search the items: %w", err)
		}

		for _, item := range items {
			err = link.service.DeleteItem(item)
			if err != nil {
				return fmt.Errorf("delete the item: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("delete %s from the secret store: %w", name, err)
	}

	return nil
}
