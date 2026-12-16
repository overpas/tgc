//go:build standin

package secret_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/overpas/tgc/internal/secret"
)

func TestStandinStoresAndDeletesASecret(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	store := new(secret.Store)

	_, found, err := store.Get(secret.BotToken)
	if err != nil || found {
		t.Fatalf("Get() before Set = %v, %v", found, err)
	}

	err = store.Set(secret.BotToken, []byte("123:abc"))
	if err != nil {
		t.Fatal(err)
	}

	got, found, err := store.Get(secret.BotToken)
	if err != nil || !found || !bytes.Equal(got, []byte("123:abc")) {
		t.Fatalf("Get() = %q, %v, %v", got, found, err)
	}

	err = store.Delete(secret.BotToken)
	if err != nil {
		t.Fatal(err)
	}

	_, found, err = store.Get(secret.BotToken)
	if err != nil || found {
		t.Fatalf("Get() after Delete = %v, %v", found, err)
	}

	err = store.Delete(secret.BotToken)
	if err != nil {
		t.Fatalf("second Delete() = %v", err)
	}
}

func TestStandinCheckFailsOnlyWhenTheSwitchHidesTheStore(t *testing.T) {
	t.Setenv("TGC_STANDIN_NO_SECRET_STORE", "")

	store := new(secret.Store)

	openErr := store.Check()

	t.Setenv("TGC_STANDIN_NO_SECRET_STORE", "1")

	hiddenErr := store.Check()

	if openErr != nil || !errors.Is(hiddenErr, secret.ErrNoStore) {
		t.Fatalf("Check() = %v with the store, %v with it hidden", openErr, hiddenErr)
	}
}
