package background

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const exitWait = 30 * time.Second

const (
	markerName     = "TGC_BACKGROUND"
	privateDirMode = 0o700
	privateMode    = 0o600
	throttleWait   = 5
)

type Agent struct {
	Program     string
	Environment map[string]string
}

func emptyAgent() Agent {
	return Agent{Program: "", Environment: nil}
}

func openIn(path string, flag int) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("open the folder of %s: %w", filepath.Base(path), err)
	}

	defer func() { _ = root.Close() }()

	file, err := root.OpenFile(filepath.Base(path), flag, privateMode)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}

	return file, nil
}

func TakeLaunchdMarker() bool {
	marked := os.Getenv(markerName) != ""

	_ = os.Unsetenv(markerName)

	return marked
}
