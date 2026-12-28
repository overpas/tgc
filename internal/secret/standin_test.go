//go:build standin

package secret_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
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

func TestStandinTellsIfASecretExistsWithoutAReadOfIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	store := new(secret.Store)

	before, beforeErr := store.Has(secret.BotToken)
	setErr := store.Set(secret.BotToken, []byte("123:abc"))
	after, afterErr := store.Has(secret.BotToken)
	_, recordErr := os.Stat(filepath.Join(home, ".tgc-standin", "secret-reads"))

	if beforeErr != nil || setErr != nil || afterErr != nil {
		t.Fatalf("errors = %v, %v, %v", beforeErr, setErr, afterErr)
	}

	if before || !after || !errors.Is(recordErr, os.ErrNotExist) {
		t.Fatalf("Has() = %v, then %v, record of reads %v, want false, true and no read",
			before, after, recordErr)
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
