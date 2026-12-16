//go:build linux

package main

import (
	"strings"
	"testing"
)

func TestLinuxTextsNameNoMacOrKeychain(t *testing.T) {
	t.Parallel()

	texts := map[string]string{
		"the removal list":  removalList,
		"the sign-out text": signedOutText,
		"the update hint":   updateRunText,
	}

	for name, text := range texts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, word := range []string{"Mac", "macOS", "keychain", "Keychain", "System Settings"} {
				if strings.Contains(text, word) {
					t.Fatalf("text = %q, want no %q", text, word)
				}
			}
		})
	}
}
