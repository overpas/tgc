package release

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
)

const (
	sysctlPath = "/usr/sbin/sysctl"
	amd64Arch  = "amd64"
	arm64Arch  = "arm64"
)

func Arch(ctx context.Context) string {
	if runtime.GOARCH != amd64Arch {
		return runtime.GOARCH
	}

	output, err := exec.CommandContext(ctx, sysctlPath, "-n", "hw.optional.arm64").Output()
	if err != nil {
		return assetArch(runtime.GOARCH, "")
	}

	return assetArch(runtime.GOARCH, string(output))
}

func assetArch(goarch, armProbe string) string {
	if goarch == amd64Arch && strings.TrimSpace(armProbe) == "1" {
		return arm64Arch
	}

	return goarch
}
