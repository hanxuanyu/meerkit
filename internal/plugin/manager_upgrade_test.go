package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hanxuanyu/meerkit/sdk"
	"github.com/hashicorp/go-hclog"
	hplugin "github.com/hashicorp/go-plugin"
	"meerkit/internal/browser"
	"meerkit/internal/core"
	"meerkit/internal/store"
)

// This subprocess exposes only the original Monitor service, without BrowserBridge.
func TestLegacyPluginProcess(t *testing.T) {
	if os.Getenv("MEERKIT_LEGACY_TEST_PROCESS") != "1" {
		return
	}
	hplugin.Serve(&hplugin.ServeConfig{
		HandshakeConfig: sdk.Handshake,
		Plugins:         map[string]hplugin.Plugin{"monitor": &sdk.MonitorPlugin{Impl: legacyProvider{}}},
		GRPCServer:      hplugin.DefaultGRPCServer,
		Logger:          hclog.New(&hclog.LoggerOptions{Output: os.Stderr}),
	})
	os.Exit(0)
}

type legacyProvider struct{}

func (legacyProvider) ListModules() ([]sdk.ModuleDescriptor, error) {
	return []sdk.ModuleDescriptor{{Type: "legacy", Name: "Legacy", Version: "1", ConfigSchema: map[string]any{"type": "object"}}}, nil
}
func (legacyProvider) ValidateConfig(_ context.Context, _ string, config json.RawMessage) error {
	if strings.Contains(string(config), "invalid") {
		return errors.New("invalid migrated configuration")
	}
	return nil
}
func (legacyProvider) Execute(context.Context, string, json.RawMessage) (sdk.Observation, error) {
	return sdk.Observation{Success: true, Result: map[string]any{}}, nil
}
func (legacyProvider) MigrateConfig(context.Context, string, string, string, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"invalid":true}`), nil
}
func (legacyProvider) Health(context.Context) error { return nil }

func legacyInstallation(t *testing.T, version, configVersion string) core.PluginInstallation {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	modules := []core.PluginModule{{Type: "legacy", Name: "Legacy", Version: "1", ConfigVersion: configVersion, ResultSchemaVersion: "1"}}
	manifest := Manifest{SchemaVersion: 1, ID: "example.legacy", Name: "Legacy", Version: version, Vendor: "Example", Description: "Legacy test plugin", URL: "https://example.com", Protocol: ProtocolRange{Min: 1, Max: 1}, Modules: modules, Runtime: &ArtifactRuntime{Mode: "direct", Args: []string{"-test.run=^TestLegacyPluginProcess$"}}}
	raw, _ := json.Marshal(manifest)
	return core.PluginInstallation{ID: manifest.ID, Name: manifest.Name, Version: version, Modules: modules, Manifest: raw, BinaryPath: binary, TrustState: trustStateUnsigned, Enabled: version == "0.1.0"}
}

func TestLegacyPluginSurvivesHostRestartAndFailedUpgrade(t *testing.T) {
	t.Setenv("MEERKIT_LEGACY_TEST_PROCESS", "1")
	manager, closeManager := newTrustTestManager(t)
	defer closeManager()
	bridge, err := browser.OpenManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager.browserManager = bridge
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	old := legacyInstallation(t, "0.1.0", "1")
	candidate := legacyInstallation(t, "0.2.0", "2")
	for _, value := range []core.PluginInstallation{old, candidate} {
		if err := manager.store.UpsertPlugin(ctx, value); err != nil {
			t.Fatal(err)
		}
	}
	// Startup restores the explicitly enabled old version, even with a newer import present.
	if err := manager.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if manager.processes[old.ID] == nil || manager.processes[old.ID].version != old.Version {
		failed, _ := manager.store.GetPlugin(ctx, old.ID, old.Version)
		logs, _ := os.ReadFile(filepath.Join(manager.root, "logs", old.ID+"-"+old.Version+".log"))
		t.Fatalf("old version was not restored: %s\n%s", failed.Error, logs)
	}
	now := time.Now().UTC()
	monitor := core.Monitor{ID: "legacy-monitor", Name: "Legacy", ModuleType: "legacy", ModuleVersion: "1", ModuleConfigVersion: "1", ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{}`), RuntimeState: json.RawMessage(`{}`), Schedules: []string{"@hourly"}, CreatedAt: now, UpdatedAt: now}
	if err := manager.store.(*store.Store).CreateMonitor(ctx, monitor); err != nil {
		t.Fatal(err)
	}
	err = manager.Enable(ctx, candidate.ID, candidate.Version, true)
	if err == nil || !strings.Contains(err.Error(), "migrated configuration") {
		t.Fatalf("expected migration validation error, got %v", err)
	}
	if manager.processes[old.ID].version != old.Version {
		t.Fatal("old process was replaced or stopped")
	}
	module, ok := manager.registry.Get("legacy")
	if !ok {
		t.Fatal("old module is unavailable")
	}
	observation, err := module.Execute(ctx, json.RawMessage(`{}`))
	if err != nil || !observation.Success {
		t.Fatalf("old module cannot execute after failed upgrade: %v", err)
	}
	saved, err := manager.store.(*store.Store).GetMonitor(ctx, monitor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ModuleConfigVersion != "1" || string(saved.ModuleConfig) != `{}` {
		t.Fatalf("configuration changed after failed upgrade: %+v", saved)
	}
}

func TestUninstallInactiveVersionKeepsRunningReplacement(t *testing.T) {
	t.Setenv("MEERKIT_LEGACY_TEST_PROCESS", "1")
	manager, closeManager := newTrustTestManager(t)
	defer closeManager()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	old := legacyInstallation(t, "0.1.0", "1")
	old.Official, old.Verified, old.TrustState = true, true, trustStateOfficial
	next := legacyInstallation(t, "0.2.0", "1")
	for _, value := range []core.PluginInstallation{old, next} {
		if err := manager.store.UpsertPlugin(ctx, value); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{"packages", "installed"} {
			if err := os.MkdirAll(filepath.Join(manager.root, dir, value.ID, value.Version), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := manager.Enable(ctx, old.ID, old.Version, false); err != nil {
		t.Fatal(err)
	}
	createTestMonitor(t, manager, "legacy")
	if err := manager.Enable(ctx, next.ID, next.Version, false); err == nil {
		t.Fatal("unsigned replacement inherited official trust")
	}
	if err := manager.Enable(ctx, next.ID, next.Version, true); err != nil {
		t.Fatal(err)
	}
	previous, err := manager.store.GetPlugin(ctx, old.ID, old.Version)
	if err != nil || previous.Enabled {
		t.Fatalf("expected disabled old version: %+v %v", previous, err)
	}
	active := manager.processes[next.ID]
	if err := manager.Uninstall(ctx, next.ID, next.Version); err == nil || !strings.Contains(err.Error(), "referenced") {
		t.Fatalf("expected active version to be protected, got %v", err)
	}
	if err := manager.Disable(ctx, old.ID, old.Version); err != nil {
		t.Fatal(err)
	}
	if err := manager.Uninstall(ctx, old.ID, old.Version); err != nil {
		t.Fatal(err)
	}
	values, err := manager.List(ctx)
	if err != nil || len(values) != 1 || values[0].Version != next.Version || !values[0].Online || values[0].Verified || manager.processes[next.ID] != active {
		t.Fatalf("replacement changed: %+v %v", values, err)
	}
	for _, dir := range []string{"packages", "installed"} {
		if _, err := os.Stat(filepath.Join(manager.root, dir, old.ID, old.Version)); !os.IsNotExist(err) {
			t.Fatalf("old %s remains: %v", dir, err)
		}
		if _, err := os.Stat(filepath.Join(manager.root, dir, next.ID, next.Version)); err != nil {
			t.Fatal(err)
		}
	}
	module, ok := manager.registry.Get("legacy")
	if !ok {
		t.Fatal("replacement module removed")
	}
	if result, err := module.Execute(ctx, json.RawMessage(`{}`)); err != nil || !result.Success {
		t.Fatalf("replacement cannot execute: %v", err)
	}
}

func TestUninstallProtectsUncoveredModules(t *testing.T) {
	manager, closeManager := newTrustTestManager(t)
	defer closeManager()
	ctx := context.Background()
	old := legacyInstallation(t, "0.1.0", "1")
	old.Enabled = false
	old.Modules = append(old.Modules, core.PluginModule{Type: "retired"})
	next := legacyInstallation(t, "0.2.0", "1")
	for _, value := range []core.PluginInstallation{old, next} {
		if err := manager.store.UpsertPlugin(ctx, value); err != nil {
			t.Fatal(err)
		}
	}
	createTestMonitor(t, manager, "legacy")
	if err := manager.Uninstall(ctx, old.ID, old.Version); err == nil || !strings.Contains(err.Error(), "referenced") {
		t.Fatalf("disabled replacement should not count as coverage: %v", err)
	}
	next.Enabled = true
	if err := manager.store.UpsertPlugin(ctx, next); err != nil {
		t.Fatal(err)
	}
	createTestMonitor(t, manager, "retired")
	if err := manager.Uninstall(ctx, old.ID, old.Version); err == nil || !strings.Contains(err.Error(), "referenced by 1 monitor") {
		t.Fatalf("only retired module should block uninstall: %v", err)
	}
}

func createTestMonitor(t *testing.T, manager *Manager, moduleType string) {
	t.Helper()
	now := time.Now().UTC()
	value := core.Monitor{ID: moduleType + "-monitor", Name: moduleType, ModuleType: moduleType, ModuleVersion: "1", ModuleConfigVersion: "1", ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{}`), RuntimeState: json.RawMessage(`{}`), Schedules: []string{"@hourly"}, CreatedAt: now, UpdatedAt: now}
	if err := manager.store.(*store.Store).CreateMonitor(t.Context(), value); err != nil {
		t.Fatal(err)
	}
}
