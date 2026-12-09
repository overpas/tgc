//go:build !standin

package attached

import "os/exec"

func ClaudeRunner() (Runner, bool) {
	path, err := exec.LookPath(claudeProgram)
	if err != nil {
		return nil, false
	}

	return runProgram(path), true
}
