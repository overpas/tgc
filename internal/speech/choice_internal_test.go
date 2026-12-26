package speech

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTheChoiceAboutVoiceMessagesIsOffAtFirstAndIsKeptInAPrivateFile(t *testing.T) {
	t.Parallel()

	folder := filepath.Join(t.TempDir(), "voice")
	engine := &Engine{folder: folder, system: linuxSystem, models: nil, look: nil, busy: nil}

	before, beforeErr := engine.Choice()
	saveErr := engine.SaveChoice(true)
	turnedOn := engine.On()
	info, statErr := os.Stat(filepath.Join(folder, "choice.json"))

	if errors.Join(beforeErr, saveErr, statErr) != nil ||
		before.On || before.Asked || !turnedOn || info.Mode().Perm() != 0o600 {
		t.Fatalf("before %+v, on %v, file %v", before, turnedOn, info)
	}
}
