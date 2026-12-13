//go:build standin

package release

import "os"

func base() string {
	if base := os.Getenv("TGC_STANDIN_RELEASES"); base != "" {
		return base
	}

	return defaultBase
}
