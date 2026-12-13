//go:build standin

package release

import (
	"context"
	"runtime"
)

func Arch(context.Context) string {
	return runtime.GOARCH
}
