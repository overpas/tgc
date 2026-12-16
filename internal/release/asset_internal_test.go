package release

import "testing"

const linuxOS = "linux"

func TestAssetNameHoldsTheSystemAndTheProcessor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		system string
		arch   string
		want   string
	}{
		{darwinOS, amd64Arch, "tgc-darwin-amd64.tar.gz"},
		{darwinOS, arm64Arch, "tgc-darwin-arm64.tar.gz"},
		{linuxOS, amd64Arch, "tgc-linux-amd64.tar.gz"},
		{linuxOS, arm64Arch, "tgc-linux-arm64.tar.gz"},
	}

	for _, testCase := range cases {
		t.Run(testCase.want, func(t *testing.T) {
			t.Parallel()

			if got := assetName(testCase.system, testCase.arch); got != testCase.want {
				t.Fatalf("assetName(%q, %q) = %q, want %q",
					testCase.system, testCase.arch, got, testCase.want)
			}
		})
	}
}

func TestSystemArchAppliesTheRosettaProbeOnlyOnMacOS(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		goos   string
		goarch string
		probe  string
		want   string
	}{
		{"amd64 macOS under Rosetta", darwinOS, amd64Arch, "1\n", arm64Arch},
		{"amd64 macOS on Intel", darwinOS, amd64Arch, "0\n", amd64Arch},
		{"amd64 Linux with a probe answer", linuxOS, amd64Arch, "1\n", amd64Arch},
		{"arm64 Linux", linuxOS, arm64Arch, "", arm64Arch},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := systemArch(
				testCase.goos, testCase.goarch, func() string { return testCase.probe },
			)
			if got != testCase.want {
				t.Fatalf("systemArch(%q, %q, %q) = %q, want %q",
					testCase.goos, testCase.goarch, testCase.probe, got, testCase.want)
			}
		})
	}
}
