//go:build darwin && standin

package background

import (
	"context"
	"os"
	"strings"
)

const standinSwitch = "TGC_STANDIN_LAUNCHCTL"

func launchctl(ctx context.Context, args ...string) (result, error) {
	program := os.Getenv(standinSwitch)
	if program == "" {
		answer := result{output: "", code: 0}
		if len(args) > 0 && args[0] == "print" {
			answer.code = notLoadedCode
		}

		return answer, record("launchctl-calls", strings.Join(args, " "))
	}

	return call(ctx, program, args...)
}
