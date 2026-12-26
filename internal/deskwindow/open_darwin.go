//go:build !standin

package deskwindow

import (
	"context"
	"os/exec"
)

func Open(ctx context.Context, target Target, folder string, command []string) error {
	limited, cancel := context.WithTimeout(ctx, commandLimit)
	defer cancel()

	if target == DesktopApp {
		run := exec.CommandContext(limited, "/usr/bin/script")
		run.Args = append(run.Args, "-q", "/dev/null")
		run.Args = append(run.Args, command...)
		run.Dir = folder

		return runToEnd(limited, run)
	}

	return openScript(folder, command, func(script string) error {
		run := exec.CommandContext(limited, "/usr/bin/open")
		run.Args = append(run.Args, script)

		return runToEnd(limited, run)
	})
}
