package mod_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/overpas/tgc/mod"
)

func TestFilesHoldTheManifestTheHooksAndARegisterModuleWithTheSocketPath(t *testing.T) {
	t.Parallel()

	socket := `/Users/o"wner/Library/Application Support/tgc/prompt.sock`

	files, err := mod.Files(socket)
	if err != nil {
		t.Fatal(err)
	}

	var plugin struct {
		Name  string `json:"name"`
		Types string `json:"types"`
	}

	var hooks struct {
		Modules []string `json:"modules"`
	}

	var market struct {
		Name    string `json:"name"`
		Plugins []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"plugins"`
	}

	literal, literalErr := json.Marshal(socket)

	errs := []error{
		literalErr,
		json.Unmarshal(files["tgc/.claude-plugin/plugin.json"], &plugin),
		json.Unmarshal(files["tgc/hooks/hooks.json"], &hooks),
		json.Unmarshal(files[".claude-plugin/marketplace.json"], &market),
	}

	register := string(files["tgc/hooks/register.ts"])

	for _, got := range errs {
		if got != nil {
			t.Fatal(got)
		}
	}

	if plugin.Name != "tgc" || len(hooks.Modules) != 1 ||
		hooks.Modules[0] != "./register.ts" {
		t.Fatalf("plugin = %+v, hooks = %+v", plugin, hooks)
	}

	if market.Name != mod.MarketplaceName || len(market.Plugins) != 1 ||
		market.Plugins[0].Name != "tgc" || market.Plugins[0].Source != "./tgc" {
		t.Fatalf("marketplace = %+v, want the plugin with a relative source", market)
	}

	_, declared := files["tgc/"+strings.TrimPrefix(plugin.Types, "./")]
	if plugin.Types == "" || !declared {
		t.Fatalf("types = %q, want a declaration file in the written set", plugin.Types)
	}

	if !strings.Contains(register, "const socketPath = "+string(literal)+"\n") ||
		strings.Contains(register, "__SOCKET_PATH__") {
		t.Fatalf("register module = %q, want the socket path as a JSON string", register)
	}
}

func TestRegisterModuleServesTheSendToolAtToolRunOnly(t *testing.T) {
	t.Parallel()

	files, err := mod.Files("/tmp/prompt.sock")
	if err != nil {
		t.Fatal(err)
	}

	register := string(files["tgc/hooks/register.ts"])

	if !strings.Contains(register, "const toolName = 'send_file'") ||
		!strings.Contains(register, "name: toolName") ||
		!strings.Contains(register, "const sendToolName = 'mcp__' + pluginName + '__' + toolName") ||
		!strings.Contains(register, "on('tool.run', { tool: sendToolName }") ||
		strings.Contains(register, "'tool.call'") {
		t.Fatal("register module = want the send tool served at tool.run and never at tool.call")
	}
}
