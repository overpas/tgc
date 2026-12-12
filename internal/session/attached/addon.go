package attached

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/overpas/tgc/internal/store"
	"github.com/overpas/tgc/mod"
)

const (
	pluginCacheDir = ".claude/plugins/cache"
	userScope      = "user"
	manifestFile   = "tgc/.claude-plugin/plugin.json"
	registerFile   = "tgc/hooks/register.ts"
)

var errNoClaude = errors.New("the claude command is not on the PATH")

type marketplaceEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type listedPlugin struct {
	ID          string `json:"id"`
	Scope       string `json:"scope"`
	Version     string `json:"version"`
	InstallPath string `json:"installPath"`
}

type pluginManifest struct {
	Version string `json:"version"`
}

func claudeList[T any](ctx context.Context, run ClaudeRunner, args ...string) ([]T, error) {
	out, err := run(ctx, args...)
	if err != nil {
		return nil, err
	}

	var found []T

	err = json.Unmarshal(out, &found)
	if err != nil {
		return nil, fmt.Errorf("read the list of claude: %w", err)
	}

	return found, nil
}

func writeAddOn(folder string, files map[string][]byte) error {
	for name, data := range files {
		target := filepath.Join(folder, name)

		err := os.MkdirAll(filepath.Dir(target), dirMode)
		if err == nil {
			err = store.WriteFileAtomic(target, data, newFileMode)
		}

		if err != nil {
			return fmt.Errorf("write the add-on: %w", err)
		}
	}

	return nil
}

func InstallAddOn(ctx context.Context, run ClaudeRunner, folder, socketPath string) error {
	if run == nil {
		return errNoClaude
	}

	files, err := mod.Files(socketPath)
	if err != nil {
		return fmt.Errorf("prepare the add-on: %w", err)
	}

	err = writeAddOn(folder, files)
	if err != nil {
		return err
	}

	market, registered, err := ownMarketplace(ctx, run)
	if err != nil {
		return err
	}

	current := registered && market.Path == folder

	if registered && !current {
		_, err = run(ctx, "plugin", "marketplace", "remove", mod.MarketplaceName)
		if err != nil {
			return err
		}
	}

	if !current {
		_, err = run(ctx, "plugin", "marketplace", "add", folder)
		if err != nil {
			return err
		}
	}

	installed, has, err := ownPlugin(ctx, run)
	if err != nil {
		return err
	}

	switch {
	case !has:
		_, err = run(ctx, "plugin", "install", mod.PluginID(), "--scope", userScope)
	case staleAddOn(installed, files):
		_, err = run(ctx, "plugin", "marketplace", "update", mod.MarketplaceName)
		if err == nil {
			_, err = run(ctx, "plugin", "update", mod.PluginID(), "--scope", userScope)
		}
	}

	return err
}

func staleAddOn(installed listedPlugin, files map[string][]byte) bool {
	var manifest pluginManifest

	err := json.Unmarshal(files[manifestFile], &manifest)
	if err != nil || installed.Version != "" && installed.Version != manifest.Version {
		return true
	}

	if installed.InstallPath == "" {
		return false
	}

	cached, err := os.ReadFile(filepath.Join(installed.InstallPath, "hooks", "register.ts"))

	return err != nil || !bytes.Equal(cached, files[registerFile])
}

func ownPlugin(ctx context.Context, run ClaudeRunner) (listedPlugin, bool, error) {
	plugins, err := claudeList[listedPlugin](ctx, run, "plugin", "list", "--json")
	if err != nil {
		return listedPlugin{ID: "", Scope: "", Version: "", InstallPath: ""}, false, err
	}

	index := slices.IndexFunc(plugins, func(plugin listedPlugin) bool {
		return plugin.ID == mod.PluginID() && plugin.Scope == userScope
	})
	if index < 0 {
		return listedPlugin{ID: "", Scope: "", Version: "", InstallPath: ""}, false, nil
	}

	return plugins[index], true, nil
}

func hasPlugin(ctx context.Context, run ClaudeRunner) (bool, error) {
	_, has, err := ownPlugin(ctx, run)

	return has, err
}

func ownMarketplace(ctx context.Context, run ClaudeRunner) (marketplaceEntry, bool, error) {
	markets, err := claudeList[marketplaceEntry](ctx, run, "plugin", "marketplace", "list", "--json")
	if err != nil {
		return marketplaceEntry{Name: "", Path: ""}, false, err
	}

	index := slices.IndexFunc(markets, func(market marketplaceEntry) bool {
		return market.Name == mod.MarketplaceName
	})
	if index < 0 {
		return marketplaceEntry{Name: "", Path: ""}, false, nil
	}

	return markets[index], true, nil
}

func cacheFolder(home string) string {
	return filepath.Join(home, pluginCacheDir, mod.MarketplaceName)
}

func HasAddOn(ctx context.Context, run ClaudeRunner, home string) (bool, error) {
	_, statErr := os.Stat(cacheFolder(home))
	cached := statErr == nil

	if run == nil {
		return cached, nil
	}

	plugin, err := hasPlugin(ctx, run)
	if err != nil {
		return cached, err
	}

	_, market, err := ownMarketplace(ctx, run)

	return cached || plugin || market, err
}

func RemoveAddOn(ctx context.Context, run ClaudeRunner, home string) error {
	var failure error

	if run != nil {
		plugin, listErr := hasPlugin(ctx, run)
		failure = listErr

		if plugin {
			_, err := run(ctx, "plugin", "uninstall", mod.PluginID(), "--scope", userScope)
			failure = errors.Join(failure, err)
		}

		_, market, err := ownMarketplace(ctx, run)
		failure = errors.Join(failure, err)

		if market {
			_, err = run(ctx, "plugin", "marketplace", "remove", mod.MarketplaceName)
			failure = errors.Join(failure, err)
		}
	}

	err := os.RemoveAll(cacheFolder(home))
	if err != nil {
		failure = errors.Join(failure, fmt.Errorf("remove the plugin cache of tgc: %w", err))
	}

	return failure
}
