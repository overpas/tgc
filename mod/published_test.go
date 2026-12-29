package mod_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTheMarketplaceLeadsToThePublishedPluginOfTheSameName(t *testing.T) {
	t.Parallel()

	var market struct {
		Name    string `json:"name"`
		Plugins []struct {
			Name        string `json:"name"`
			Source      string `json:"source"`
			Description string `json:"description"`
		} `json:"plugins"`
	}

	var plugin struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
		Description string `json:"description"`
		Version     string `json:"version"`
	}

	marketData, marketErr := os.ReadFile("../.claude-plugin/marketplace.json")
	pluginData, pluginErr := os.ReadFile("../plugin/.claude-plugin/plugin.json")

	for _, got := range []error{marketErr, pluginErr} {
		if got != nil {
			t.Fatal(got)
		}
	}

	for _, got := range []error{
		json.Unmarshal(marketData, &market),
		json.Unmarshal(pluginData, &plugin),
	} {
		if got != nil {
			t.Fatal(got)
		}
	}

	if len(market.Plugins) != 1 || market.Plugins[0].Source != "./plugin" {
		t.Fatalf("marketplace = %+v", market)
	}

	id := market.Plugins[0].Name + "@" + market.Name
	if id != "tgc@tgc" || plugin.Name != market.Plugins[0].Name {
		t.Fatalf("plugin id = %q, manifest = %+v", id, plugin)
	}

	if plugin.DisplayName != "TGC" || plugin.Version == "" ||
		plugin.Description != market.Plugins[0].Description {
		t.Fatalf("plugin = %+v", plugin)
	}
}

func TestThePublishedPluginHoldsOnlyTextAndTheIcon(t *testing.T) {
	t.Parallel()

	var files []string

	var manifest map[string]json.RawMessage

	var market struct {
		Plugins []map[string]json.RawMessage `json:"plugins"`
	}

	walkErr := filepath.WalkDir("../plugin", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		files = append(files, filepath.ToSlash(path))

		return nil
	})

	data, readErr := os.ReadFile("../plugin/.claude-plugin/plugin.json")
	marketData, marketErr := os.ReadFile("../.claude-plugin/marketplace.json")

	for _, got := range []error{walkErr, readErr, marketErr} {
		if got != nil {
			t.Fatal(got)
		}
	}

	for _, got := range []error{
		json.Unmarshal(data, &manifest),
		json.Unmarshal(marketData, &market),
	} {
		if got != nil {
			t.Fatal(got)
		}
	}

	slices.Sort(files)

	want := []string{
		"../plugin/.claude-plugin/icon.png",
		"../plugin/.claude-plugin/plugin.json",
		"../plugin/README.md",
		"../plugin/skills/setup/SKILL.md",
	}
	if !slices.Equal(files, want) {
		t.Fatalf("files = %q, want %q", files, want)
	}

	keys := slices.Sorted(maps.Keys(manifest))
	permitted := []string{
		"author", "description", "displayName", "documentationUrl", "homepage", "keywords",
		"license", "name", "repository", "supportUrl", "version",
	}

	if !slices.Equal(keys, permitted) {
		t.Fatalf("manifest keys = %q, want %q", keys, permitted)
	}

	if len(market.Plugins) != 1 {
		t.Fatalf("marketplace entries = %d, want 1", len(market.Plugins))
	}

	entryKeys := slices.Sorted(maps.Keys(market.Plugins[0]))
	entryPermitted := []string{"description", "name", "source"}

	if !slices.Equal(entryKeys, entryPermitted) {
		t.Fatalf("marketplace entry keys = %q, want %q", entryKeys, entryPermitted)
	}
}

func TestTheIconOfThePublishedPluginIsThePictureOfTheBot(t *testing.T) {
	t.Parallel()

	icon, iconErr := os.ReadFile("../plugin/.claude-plugin/icon.png")
	picture, pictureErr := os.ReadFile("../cmd/tgc/picture.png")

	for _, got := range []error{iconErr, pictureErr} {
		if got != nil {
			t.Fatal(got)
		}
	}

	if !bytes.Equal(icon, picture) {
		t.Fatal("the icon differs from the picture of the bot")
	}
}

func TestTheSetupSkillShowsTheInstallLineOfTheReadme(t *testing.T) {
	t.Parallel()

	readme, readmeErr := os.ReadFile("../README.md")
	skill, skillErr := os.ReadFile("../plugin/skills/setup/SKILL.md")

	for _, got := range []error{readmeErr, skillErr} {
		if got != nil {
			t.Fatal(got)
		}
	}

	var line string

	for candidate := range strings.Lines(string(readme)) {
		if strings.Contains(candidate, "curl ") && strings.Contains(candidate, "| bash") &&
			!strings.Contains(candidate, "TGC_INSTALL_DIR") {
			line = strings.TrimSpace(candidate)
		}
	}

	if line == "" || !strings.Contains(string(skill), line) {
		t.Fatalf("the skill lacks the install line of the README %q", line)
	}
}
