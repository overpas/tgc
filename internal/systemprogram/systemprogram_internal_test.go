package systemprogram

import "testing"

func TestFindGivesTheSystemPathOfAProgram(t *testing.T) {
	t.Parallel()

	found, ok := Find("sh")
	_, missing := Find("tgc-no-such-program")

	if !ok || (found != "/usr/bin/sh" && found != "/bin/sh") || missing {
		t.Fatalf("Find() = %q %v, missing %v", found, ok, missing)
	}
}
