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
	manifestPath    = ".claude-plugin/plugin.json"
	ModulePath      = "hooks/register.ts"
)

//go:embed files
var embedded embed.FS

func PluginID() string {
	return pluginName + "@" + MarketplaceName
}

func pluginPath(relative string) string {
	return pluginName + "/" + relative
}

func PluginFile(files map[string][]byte, relative string) []byte {
	return files[pluginPath(relative)]
}

func PluginVersion(files map[string][]byte) (string, error) {
	var manifest struct {
		Version string `json:"version"`
	}

	err := json.Unmarshal(PluginFile(files, manifestPath), &manifest)
	if err != nil {
		return "", fmt.Errorf("read the manifest of the add-on: %w", err)
	}

	return manifest.Version, nil
}

func Files(socketPath string) (map[string][]byte, error) {
	literal, err := json.Marshal(socketPath)
	if err != nil {
		return nil, fmt.Errorf("encode the socket path: %w", err)
	}

	layout := map[string]string{
		".claude-plugin/marketplace.json": "files/marketplace.json",
		pluginPath(manifestPath):          "files/plugin.json",
		pluginPath("hooks/hooks.json"):    "files/hooks.json",
		pluginPath("types/index.d.ts"):    "files/index.d.ts",
		pluginPath(ModulePath):            "files/register.ts",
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
