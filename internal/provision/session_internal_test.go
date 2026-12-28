//go:build !standin

package provision

import (
	"errors"
	"slices"
	"testing"
)

var errNoRead = errors.New("the store must not be read")

type unreadableStore struct {
	stored []byte
}

func (*unreadableStore) Get(string) ([]byte, bool, error) {
	return nil, false, errNoRead
}

func (store *unreadableStore) Set(_ string, value []byte) error {
	store.stored = value

	return nil
}

func TestSessionStorageGivesTheKnownSignInWithoutAReadOfTheStore(t *testing.T) {
	t.Parallel()

	store := &unreadableStore{stored: nil}
	storage := &secretStorage{store: store, signIn: []byte("first")}

	before, beforeErr := storage.LoadSession(t.Context())
	storeErr := storage.StoreSession(t.Context(), []byte("second"))
	after, afterErr := storage.LoadSession(t.Context())

	if beforeErr != nil || storeErr != nil || afterErr != nil {
		t.Fatalf("errors = %v, %v, %v", beforeErr, storeErr, afterErr)
	}

	got := []string{string(before), string(after), string(store.stored)}
	if !slices.Equal(got, []string{"first", "second", "second"}) {
		t.Fatalf("sign-ins = %q, want the known one, then the stored one", got)
	}
}
