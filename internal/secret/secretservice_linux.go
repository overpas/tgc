//go:build linux && !standin

package secret

import (
	"errors"
	"fmt"
	"sync"

	"github.com/keybase/go-keychain/secretservice"
)

const (
	service     = "tgc"
	serviceKey  = "service"
	nameKey     = "name"
	lockedProp  = "org.freedesktop.Secret.Collection.Locked"
	labelPrefix = "tgc "
)

var errNotBytes = errors.New("the secret store sent a secret that tgc cannot read")

type connection struct {
	client  *secretservice.SecretService
	session *secretservice.Session
}

type Store struct {
	mutex  sync.Mutex
	client *secretservice.SecretService
}

func listOf[T any](item T) []T {
	return []T{item}
}

func attributes(name string) secretservice.Attributes {
	return secretservice.Attributes{serviceKey: service, nameKey: name}
}

func (store *Store) Check() error {
	return store.use(func(*connection) error { return nil })
}

func (store *Store) Set(name string, value []byte) error {
	err := store.use(func(link *connection) error {
		wrapped, err := link.session.NewSecret(value)
		if err != nil {
			return fmt.Errorf("protect the secret: %w", err)
		}

		properties := secretservice.NewSecretProperties(labelPrefix+name, attributes(name))

		_, err = link.client.CreateItem(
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

func (store *Store) Get(name string) ([]byte, bool, error) {
	var data []byte

	found := false

	err := store.use(func(link *connection) error {
		items, err := link.client.SearchCollection(secretservice.DefaultCollection, attributes(name))
		if err != nil {
			return fmt.Errorf("search the items: %w", err)
		}

		if len(items) == 0 {
			return nil
		}

		data, err = link.client.GetSecret(items[0], *link.session)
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

func (store *Store) Has(name string) (bool, error) {
	found := false

	err := store.use(func(link *connection) error {
		items, err := link.client.SearchCollection(secretservice.DefaultCollection, attributes(name))
		if err != nil {
			return fmt.Errorf("search the items: %w", err)
		}

		found = len(items) > 0

		return nil
	})
	if err != nil {
		return false, fmt.Errorf("look for %s in the secret store: %w", name, err)
	}

	return found, nil
}

func (store *Store) Delete(name string) error {
	err := store.use(func(link *connection) error {
		items, err := link.client.SearchCollection(secretservice.DefaultCollection, attributes(name))
		if err != nil {
			return fmt.Errorf("search the items: %w", err)
		}

		for _, item := range items {
			err = link.client.DeleteItem(item)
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

func (store *Store) shared() (*secretservice.SecretService, error) {
	if store.client != nil {
		return store.client, nil
	}

	client, err := secretservice.NewService()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoStore, err)
	}

	store.client = client

	return client, nil
}

func (store *Store) connect() (*connection, error) {
	client, err := store.shared()
	if err != nil {
		return nil, err
	}

	session, err := client.OpenSession(secretservice.AuthenticationDHAES)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoStore, err)
	}

	locked, err := client.Obj(secretservice.DefaultCollection).GetProperty(lockedProp)
	if err != nil {
		client.CloseSession(session)

		return nil, fmt.Errorf("%w: the default collection is missing: %w", ErrNoStore, err)
	}

	isLocked, _ := locked.Value().(bool)
	if isLocked {
		err = client.Unlock(listOf(secretservice.DefaultCollection))
		if err != nil {
			client.CloseSession(session)

			return nil, fmt.Errorf("%w: %w", ErrStillLocked, err)
		}
	}

	return &connection{client: client, session: session}, nil
}

func (store *Store) use(action func(*connection) error) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	link, err := store.connect()
	if err != nil {
		return err
	}

	defer link.client.CloseSession(link.session)

	return action(link)
}
