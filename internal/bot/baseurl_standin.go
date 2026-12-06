//go:build standin

package bot

import "os"

func APIBase() string {
	if base := os.Getenv("TGC_STANDIN_BOT_API"); base != "" {
		return base
	}

	return "https://api.telegram.org"
}
