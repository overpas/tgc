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

func arch(ctx context.Context) string {
	probe := ""

	if runtime.GOARCH == amd64Arch {
		output, _ := exec.CommandContext(ctx, sysctlPath, "-n", "hw.optional.arm64").Output()
		probe = string(output)
	}

	return assetArch(runtime.GOARCH, probe)
}

func assetArch(goarch, armProbe string) string {
	if goarch == amd64Arch && strings.TrimSpace(armProbe) == "1" {
		return arm64Arch
	}

	return goarch
}
