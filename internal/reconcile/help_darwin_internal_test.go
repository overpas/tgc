//go:build darwin

package reconcile

import "testing"

func TestMacHelpTextStaysAsItWas(t *testing.T) {
	t.Parallel()

	want := "tgc starts agent sessions on your Mac.\n" +
		"Send /new to see your recent projects. Tap one to start a session in its own topic.\n" +
		"Send /settings to see or change the settings of tgc."

	if helpText != want {
		t.Fatalf("helpText = %q, want %q", helpText, want)
	}
}
