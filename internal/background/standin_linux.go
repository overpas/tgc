//go:build linux && standin

package background

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

			if slices.Contains(args, unitPathProp) {
				home, err := os.UserHomeDir()
				if err != nil {
					return result{}, fmt.Errorf("find the home folder: %w", err)
				}

				answer.output = "UnitPath=" + filepath.Join(home, ".config", userFolder) + "\n"
			}
		}

		return answer, record("systemctl-calls", strings.Join(scoped(args), " "))
	}

	return call(ctx, program, scoped(args)...)
}
