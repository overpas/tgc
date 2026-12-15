//go:build linux

package reconcile

import (
	"strings"
	"testing"
)

func TestLinuxHelpTextNamesNoMac(t *testing.T) {
	t.Parallel()

	if strings.Contains(helpText, "Mac") || !strings.Contains(helpText, "your computer") {
		t.Fatalf("helpText = %q, want your computer and no Mac", helpText)
	}
}
