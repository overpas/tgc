//go:build standin

package attached

import "os"

const standinSwitch = "TGC_STANDIN_CLAUDE"

func ClaudeRunner() (Runner, bool) {
	path := os.Getenv(standinSwitch)
	if path == "" {
		return nil, false
	}

	return runProgram(path), true
}
