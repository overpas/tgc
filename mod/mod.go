package mod

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	MarketplaceName = "tgc-local"
	pluginName      = "tgc"
	socketMarker    = "__SOCKET_PATH__"
)

//go:embed files
var embedded embed.FS

func PluginID() string {
	return pluginName + "@" + MarketplaceName
}

func Files(socketPath string) (map[string][]byte, error) {
	literal, err := json.Marshal(socketPath)
	if err != nil {
		return nil, fmt.Errorf("encode the socket path: %w", err)
	}

	layout := map[string]string{
		".claude-plugin/marketplace.json": "files/marketplace.json",
		"tgc/.claude-plugin/plugin.json":  "files/plugin.json",
		"tgc/hooks/hooks.json":            "files/hooks.json",
		"tgc/types/index.d.ts":            "files/index.d.ts",
		"tgc/hooks/register.ts":           "files/register.ts",
	}

	found := make(map[string][]byte, len(layout))

	for target, source := range layout {
		data, readErr := embedded.ReadFile(source)
		if readErr != nil {
			return nil, fmt.Errorf("read the embedded file %s: %w", source, readErr)
		}

		found[target] = []byte(strings.ReplaceAll(string(data), socketMarker, string(literal)))
	}

	return found, nil
}
