package owned

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
)

var errSessionID = errors.New("the id of the session is not valid")

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func WindowCommand(sessionID string, desktopApp bool) ([]string, error) {
	if !sessionIDPattern.MatchString(sessionID) {
		return nil, errSessionID
	}

	path, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("find claude on the PATH: %w", err)
	}

	if desktopApp {
		return []string{path, "--desktop", resumeFlag, sessionID}, nil
	}

	return []string{path, resumeFlag, sessionID}, nil
}
