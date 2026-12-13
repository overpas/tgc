//go:build !standin

package release

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
)

const sysctlPath = "/usr/sbin/sysctl"

func Arch(ctx context.Context) string {
	if runtime.GOARCH != "amd64" {
		return runtime.GOARCH
	}

	output, err := exec.CommandContext(ctx, sysctlPath, "-n", "hw.optional.arm64").Output()
	if err == nil && strings.TrimSpace(string(output)) == "1" {
		return "arm64"
	}

	return runtime.GOARCH
}
