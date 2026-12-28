//go:build linux && standin

package background

import (
	"context"
	"os"
	"slices"
	"strings"

	"github.com/overpas/tgc/internal/standin"
)

const standinSwitch = "TGC_STANDIN_SYSTEMCTL"

const showNotLoaded = "LoadState=not-found\nActiveState=inactive\nSubState=dead\nMainPID=0\n"

func standinAnswer(args []string) (result, error) {
	if len(args) == 0 || args[0] != showVerb {
		return result{output: "", code: 0}, nil
	}

	if !slices.Contains(args, unitPathProp) {
		return result{output: showNotLoaded, code: 0}, nil
	}

	folder, err := preferredFolder()
	if err != nil {
		return result{output: "", code: 0}, err
	}

	return result{output: "UnitPath=" + folder + "\n", code: 0}, nil
}

func systemctl(ctx context.Context, args ...string) (result, error) {
	program := os.Getenv(standinSwitch)
	if program != "" {
		return call(ctx, program, scoped(args)...)
	}

	answer, err := standinAnswer(args)
	if err != nil {
		return result{output: "", code: 0}, err
	}

	return answer, standin.Record("systemctl-calls", strings.Join(scoped(args), " "))
}
