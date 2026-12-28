//go:build standin

package background

import (
	"context"

	"github.com/overpas/tgc/internal/standin"
)

func Notify(_ context.Context, message string) error {
	return standin.Record("notifications", message)
}
