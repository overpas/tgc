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
	darwinOS   = "darwin"
)

func arch(ctx context.Context) string {
	probe := ""

	if runtime.GOOS == darwinOS && runtime.GOARCH == amd64Arch {
		output, _ := exec.CommandContext(ctx, sysctlPath, "-n", "hw.optional.arm64").Output()
		probe = string(output)
	}

	return systemArch(runtime.GOOS, runtime.GOARCH, probe)
}

func assetName(system, arch string) string {
	return "tgc-" + system + "-" + arch + ".tar.gz"
}

func systemArch(goos, goarch, armProbe string) string {
	if goos != darwinOS {
		return goarch
	}

	return assetArch(goarch, armProbe)
}

func assetArch(goarch, armProbe string) string {
	if goarch == amd64Arch && strings.TrimSpace(armProbe) == "1" {
		return arm64Arch
	}

	return goarch
}
