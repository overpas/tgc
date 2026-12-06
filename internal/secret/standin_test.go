//go:build standin

package secret_test

import (
	"bytes"
	"testing"

	"github.com/overpas/tgc/internal/secret"
)

func TestStandinStoresAndDeletesASecret(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	_, found, err := secret.Get(secret.BotToken)
	if err != nil || found {
		t.Fatalf("Get() before Set = %v, %v", found, err)
	}

	err = secret.Set(secret.BotToken, []byte("123:abc"))
	if err != nil {
		t.Fatal(err)
	}

	got, found, err := secret.Get(secret.BotToken)
	if err != nil || !found || !bytes.Equal(got, []byte("123:abc")) {
		t.Fatalf("Get() = %q, %v, %v", got, found, err)
	}

	err = secret.Delete(secret.BotToken)
	if err != nil {
		t.Fatal(err)
	}

	_, found, err = secret.Get(secret.BotToken)
	if err != nil || found {
		t.Fatalf("Get() after Delete = %v, %v", found, err)
	}

	err = secret.Delete(secret.BotToken)
	if err != nil {
		t.Fatalf("second Delete() = %v", err)
	}
}
