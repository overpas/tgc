//go:build !standin

package deskwindow

import (
	"context"
)

func Open(ctx context.Context, target Target, folder string, command []string) error {
	limited, cancel := context.WithTimeout(ctx, commandLimit)
	defer cancel()

	if target == DesktopApp {
		run := newCommand(limited, "/usr/bin/script")
		run.Args = append(run.Args, "-q", "/dev/null")
		run.Args = append(run.Args, command...)
		run.Dir = folder

		return runToEnd(limited, run)
	}

	return openScript(folder, command, func(script string) error {
		run := newCommand(limited, "/usr/bin/open")
		run.Args = append(run.Args, script)

		return runToEnd(limited, run)
	})
}
