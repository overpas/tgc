package attached

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/overpas/tgc/internal/store"
	"github.com/overpas/tgc/mod"
)

const (
	claudeProgram  = "claude"
	pluginCacheDir = ".claude/plugins/cache"
	userScope      = "user"
	addOnFileMode  = 0o600
	addOnDirMode   = 0o700
)

type Runner func(ctx context.Context, args ...string) ([]byte, error)

func runProgram(path string) Runner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		var stderr bytes.Buffer

		command := exec.CommandContext(ctx, claudeProgram)
		command.Path = path
		command.Args = append(command.Args, args...)
		command.Stderr = &stderr

		out, err := command.Output()
		if err != nil {
			return out, fmt.Errorf(
				"run claude %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()),
			)
		}

		return out, nil
	}
}

type listedMarketplace struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type listedPlugin struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
}

func listed[T any](ctx context.Context, run Runner, args ...string) ([]T, error) {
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

func writeAddOn(folder, socketPath string) error {
	files, err := mod.Files(socketPath)
	if err != nil {
		return fmt.Errorf("prepare the add-on: %w", err)
	}

	for name, data := range files {
		target := filepath.Join(folder, name)

		err = os.MkdirAll(filepath.Dir(target), addOnDirMode)
		if err == nil {
			err = store.WriteFileAtomic(target, data, addOnFileMode)
		}

		if err != nil {
			return fmt.Errorf("write the add-on: %w", err)
		}
	}

	return nil
}

func InstallAddOn(ctx context.Context, run Runner, folder, socketPath string) error {
	err := writeAddOn(folder, socketPath)
	if err != nil {
		return err
	}

	markets, err := listed[listedMarketplace](ctx, run, "plugin", "marketplace", "list", "--json")
	if err != nil {
		return err
	}

	registered := slices.ContainsFunc(markets, func(market listedMarketplace) bool {
		return market.Name == mod.MarketplaceName
	})
	current := slices.ContainsFunc(markets, func(market listedMarketplace) bool {
		return market.Name == mod.MarketplaceName && market.Path == folder
	})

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

	has, err := hasPlugin(ctx, run)
	if err != nil || has {
		return err
	}

	_, err = run(ctx, "plugin", "install", mod.PluginID(), "--scope", userScope)

	return err
}

func hasPlugin(ctx context.Context, run Runner) (bool, error) {
	plugins, err := listed[listedPlugin](ctx, run, "plugin", "list", "--json")
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(plugins, func(plugin listedPlugin) bool {
		return plugin.ID == mod.PluginID() && plugin.Scope == userScope
	}), nil
}

func hasMarketplace(ctx context.Context, run Runner) (bool, error) {
	markets, err := listed[listedMarketplace](ctx, run, "plugin", "marketplace", "list", "--json")
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(markets, func(market listedMarketplace) bool {
		return market.Name == mod.MarketplaceName
	}), nil
}

func cacheFolder(home string) string {
	return filepath.Join(home, pluginCacheDir, mod.MarketplaceName)
}

func HasAddOn(ctx context.Context, run Runner, home string) (bool, error) {
	_, statErr := os.Stat(cacheFolder(home))
	if statErr == nil {
		return true, nil
	}

	if run == nil {
		return false, nil
	}

	plugin, err := hasPlugin(ctx, run)
	if err != nil {
		return false, err
	}

	market, err := hasMarketplace(ctx, run)

	return plugin || market, err
}

func RemoveAddOn(ctx context.Context, run Runner, home string) error {
	var failure error

	if run != nil {
		plugin, err := hasPlugin(ctx, run)
		failure = err

		if plugin {
			_, err = run(ctx, "plugin", "uninstall", mod.PluginID(), "--scope", userScope)
			failure = errors.Join(failure, err)
		}

		market, err := hasMarketplace(ctx, run)
		failure = errors.Join(failure, err)

		if market {
			_, err = run(ctx, "plugin", "marketplace", "remove", mod.MarketplaceName)
			failure = errors.Join(failure, err)
		}
	}

	return errors.Join(failure, os.RemoveAll(cacheFolder(home)))
}
