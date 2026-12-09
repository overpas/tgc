package attached

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/overpas/tgc/mod"
)

type fakeClaude struct {
	mutex   sync.Mutex
	calls   []string
	markets map[string]string
	plugin  bool
}

func (f *fakeClaude) run(_ context.Context, args ...string) ([]byte, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	line := strings.Join(args, " ")
	f.calls = append(f.calls, line)

	switch {
	case line == "plugin marketplace list --json":
		out := make([]map[string]string, 0, len(f.markets))
		for name, path := range f.markets {
			out = append(out, map[string]string{"name": name, "path": path})
		}

		data, err := json.Marshal(out)
		if err != nil {
			return nil, fmt.Errorf("encode the list: %w", err)
		}

		return data, nil
	case line == "plugin list --json":
		out := []map[string]string{}
		if f.plugin {
			out = append(out, map[string]string{"id": mod.PluginID(), "scope": "user"})
		}

		data, err := json.Marshal(out)
		if err != nil {
			return nil, fmt.Errorf("encode the list: %w", err)
		}

		return data, nil
	case strings.HasPrefix(line, "plugin marketplace add "):
		f.markets[mod.MarketplaceName] = args[len(args)-1]
	case strings.HasPrefix(line, "plugin marketplace remove "):
		delete(f.markets, mod.MarketplaceName)
	case strings.HasPrefix(line, "plugin install "):
		f.plugin = true
	case strings.HasPrefix(line, "plugin uninstall "):
		f.plugin = false
	}

	return nil, nil
}

func (f *fakeClaude) changes() []string {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	var changes []string

	for _, call := range f.calls {
		if !strings.HasSuffix(call, "--json") {
			changes = append(changes, call)
		}
	}

	return changes
}

func TestInstallAddOnWritesTheFilesAndRegistersThemOnceAcrossTwoRuns(t *testing.T) {
	t.Parallel()

	folder := filepath.Join(t.TempDir(), "addon")
	fake := &fakeClaude{mutex: sync.Mutex{}, calls: nil, markets: map[string]string{}, plugin: false}

	first := InstallAddOn(t.Context(), fake.run, folder, "/tmp/p.sock")
	second := InstallAddOn(t.Context(), fake.run, folder, "/tmp/p.sock")

	_, statErr := os.Stat(filepath.Join(folder, "tgc/hooks/register.ts"))

	want := []string{
		"plugin marketplace add " + folder,
		"plugin install " + mod.PluginID() + " --scope user",
	}
	got := fake.changes()

	if first != nil || second != nil || statErr != nil ||
		strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf(
			"errors = %v, %v, %v; changes = %q, want %q", first, second, statErr, got, want,
		)
	}
}

func TestRemoveAddOnUnregistersItAndDeletesTheCacheFolder(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	cache := cacheFolder(home)
	fake := &fakeClaude{
		mutex: sync.Mutex{}, calls: nil, markets: map[string]string{mod.MarketplaceName: "/x"},
		plugin: true,
	}

	mkErr := os.MkdirAll(filepath.Join(cache, "tgc"), 0o700)

	found, foundErr := HasAddOn(t.Context(), fake.run, home)
	err := RemoveAddOn(t.Context(), fake.run, home)

	_, statErr := os.Stat(cache)

	want := []string{
		"plugin uninstall " + mod.PluginID() + " --scope user",
		"plugin marketplace remove " + mod.MarketplaceName,
	}
	got := fake.changes()

	if mkErr != nil || foundErr != nil || !found || err != nil ||
		!errors.Is(statErr, os.ErrNotExist) || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf(
			"found = %v, remove = %v, cache = %v, changes = %q, want %q",
			found, err, statErr, got, want,
		)
	}
}

func TestRemoveAddOnDeletesTheCacheFolderWithoutClaude(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	mkErr := os.MkdirAll(filepath.Join(cacheFolder(home), "tgc"), 0o700)

	found, foundErr := HasAddOn(t.Context(), nil, home)
	err := RemoveAddOn(t.Context(), nil, home)

	_, statErr := os.Stat(cacheFolder(home))

	if mkErr != nil || foundErr != nil || !found || err != nil || !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("found = %v, remove = %v, cache = %v", found, err, statErr)
	}
}
