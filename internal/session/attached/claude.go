package attached

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/overpas/tgc/internal/session/owned"
)

type ClaudeRunner func(ctx context.Context, args ...string) ([]byte, error)

func FindClaude() (ClaudeRunner, bool) {
	if owned.CheckClaude() != nil {
		return nil, false
	}

	return func(ctx context.Context, args ...string) ([]byte, error) {
		var stderr bytes.Buffer

		command := owned.ClaudeCommand(ctx, args...)
		command.Stderr = &stderr

		out, err := command.Output()
		if err != nil {
			return out, fmt.Errorf(
				"run claude %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()),
			)
		}

		return out, nil
	}, true
}
