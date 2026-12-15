//go:build linux && standin

package background

import (
	"context"
	"os"
	"strings"
)

const standinSwitch = "TGC_STANDIN_SYSTEMCTL"

const showNotLoaded = "LoadState=not-found\nActiveState=inactive\nSubState=dead\nMainPID=0\n"

func systemctl(ctx context.Context, args ...string) (result, error) {
	program := os.Getenv(standinSwitch)
	if program == "" {
		answer := result{output: "", code: 0}
		if len(args) > 0 && args[0] == showVerb {
			answer.output = showNotLoaded
		}

		return answer, record("systemctl-calls", strings.Join(scoped(args), " "))
	}

	return call(ctx, program, scoped(args)...)
}
