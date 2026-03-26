package viper

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type sampleConfig struct {
	Name string `mapstructure:"name"`
	Port int    `mapstructure:"port"`
	Env  string `mapstructure:"env"`
}

func TestDefaultLoaderOptions(t *testing.T) {
	opts := DefaultLoaderOptions[sampleConfig]()
	if opts == nil {
		t.Fatal("expected default options")
	}
	if opts.ConfigName != "config" {
		t.Fatalf("unexpected config name: %q", opts.ConfigName)
	}
	if opts.ConfigType != "yaml" {
		t.Fatalf("unexpected config type: %q", opts.ConfigType)
	}
	if opts.ReloadDebounce <= 0 {
		t.Fatalf("expected positive debounce, got %v", opts.ReloadDebounce)
	}
}

func TestNewViperWithNilOptionsUsesDefaults(t *testing.T) {
	loader := NewViper[sampleConfig](nil)
	if loader == nil {
		t.Fatal("expected loader instance")
	}
	if loader.options == nil {
		t.Fatal("expected loader options")
	}
	if loader.GetViper() == nil {
		t.Fatal("expected underlying viper instance")
	}
	if loader.options.ConfigName != "config" {
		t.Fatalf("unexpected default config name: %q", loader.options.ConfigName)
	}
}

func TestLoadWithEnvExpansionAndGetCurrent(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("VIPER_TEST_ENV", "production")

	configFile := filepath.Join(tmp, "app.yaml")
	content := "name: chatbot\nport: 3000\nenv: ${VIPER_TEST_ENV}\n"
	if err := os.WriteFile(configFile, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	loader := NewViper[sampleConfig](&LoaderOptions[sampleConfig]{
		ConfigName:     "app",
		ConfigType:     "yaml",
		ConfigPaths:    []string{tmp},
		WatchConfig:    false,
		ReloadDebounce: 5 * time.Millisecond,
	})

	cfg, err := loader.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Name != "chatbot" || cfg.Port != 3000 || cfg.Env != "production" {
		t.Fatalf("unexpected loaded config: %+v", *cfg)
	}

	current := loader.GetCurrent()
	if current == nil || current.Name != "chatbot" {
		t.Fatalf("unexpected current config: %+v", current)
	}
}

func TestLoadWithMissingFileReturnsZeroValueConfig(t *testing.T) {
	loader := NewViper[sampleConfig](&LoaderOptions[sampleConfig]{
		ConfigName:  "missing",
		ConfigType:  "yaml",
		ConfigPaths: []string{t.TempDir()},
	})

	cfg, err := loader.Load()
	if err != nil {
		t.Fatalf("expected no error when config file is missing, got %v", err)
	}
	if cfg == nil {
		t.Fatal("expected zero-value config")
	}
	if cfg.Name != "" || cfg.Port != 0 || cfg.Env != "" {
		t.Fatalf("unexpected non-zero config: %+v", *cfg)
	}
}

func TestLoadReturnsErrorForInvalidYAML(t *testing.T) {
	tmp := t.TempDir()
	configFile := filepath.Join(tmp, "app.yaml")
	if err := os.WriteFile(configFile, []byte("name: [\n"), 0o644); err != nil {
		t.Fatalf("write invalid config: %v", err)
	}

	loader := NewViper[sampleConfig](&LoaderOptions[sampleConfig]{
		ConfigName:  "app",
		ConfigType:  "yaml",
		ConfigPaths: []string{tmp},
	})

	_, err := loader.Load()
	if err == nil {
		t.Fatal("expected load error for invalid yaml")
	}
	if !errors.Is(err, ErrConfigFileReadFailed) {
		t.Fatalf("expected ErrConfigFileReadFailed, got %v", err)
	}
}

func TestLoadWithValidationReturnsValidationError(t *testing.T) {
	tmp := t.TempDir()
	configFile := filepath.Join(tmp, "app.yaml")
	if err := os.WriteFile(configFile, []byte("name: chatbot\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	loader := NewViper[sampleConfig](&LoaderOptions[sampleConfig]{
		ConfigName:  "app",
		ConfigType:  "yaml",
		ConfigPaths: []string{tmp},
	})

	valErr := errors.New("name is not allowed")
	_, err := loader.LoadWithValidation(func(_ *sampleConfig) error {
		return valErr
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !errors.Is(err, ErrConfigValidationFailed) {
		t.Fatalf("expected ErrConfigValidationFailed, got %v", err)
	}
	if !errors.Is(err, valErr) {
		t.Fatalf("expected wrapped validation error, got %v", err)
	}
}

func TestSubscribeUnsubscribeAndStop(t *testing.T) {
	loader := NewViper[sampleConfig](nil)

	ch1 := loader.Subscribe()
	loader.Unsubscribe(ch1)
	if _, ok := <-ch1; ok {
		t.Fatal("expected unsubscribed channel to be closed")
	}

	ch2 := loader.Subscribe()
	loader.Stop()
	if _, ok := <-ch2; ok {
		t.Fatal("expected channel to be closed after Stop")
	}
}

func TestReloadUpdatesCurrentAndNotifiesSubscribers(t *testing.T) {
	tmp := t.TempDir()
	configFile := filepath.Join(tmp, "app.yaml")
	if err := os.WriteFile(configFile, []byte("name: one\nport: 100\n"), 0o644); err != nil {
		t.Fatalf("write initial config: %v", err)
	}

	loader := NewViper[sampleConfig](&LoaderOptions[sampleConfig]{
		ConfigName:  "app",
		ConfigType:  "yaml",
		ConfigPaths: []string{tmp},
	})
	if _, err := loader.Load(); err != nil {
		t.Fatalf("load initial config: %v", err)
	}

	// loadConfig swaps out the underlying viper instance; set explicit file path
	// so Reload can read from disk in this test.
	loader.viper.SetConfigFile(configFile)

	ch := loader.Subscribe()
	if err := os.WriteFile(configFile, []byte("name: two\nport: 200\n"), 0o644); err != nil {
		t.Fatalf("write updated config: %v", err)
	}

	if err := loader.Reload(); err != nil {
		t.Fatalf("reload config: %v", err)
	}

	current := loader.GetCurrent()
	if current == nil || current.Name != "two" || current.Port != 200 {
		t.Fatalf("unexpected current config after reload: %+v", current)
	}

	select {
	case ev := <-ch:
		if ev.Error != nil {
			t.Fatalf("unexpected event error: %v", ev.Error)
		}
		if ev.NewConfig == nil || ev.NewConfig.Name != "two" {
			t.Fatalf("unexpected new config in event: %+v", ev.NewConfig)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reload event")
	}
}

func TestReloadErrorNotifiesSubscribers(t *testing.T) {
	tmp := t.TempDir()
	configFile := filepath.Join(tmp, "app.yaml")
	if err := os.WriteFile(configFile, []byte("name: one\n"), 0o644); err != nil {
		t.Fatalf("write initial config: %v", err)
	}

	loader := NewViper[sampleConfig](&LoaderOptions[sampleConfig]{
		ConfigName:  "app",
		ConfigType:  "yaml",
		ConfigPaths: []string{tmp},
	})
	if _, err := loader.Load(); err != nil {
		t.Fatalf("load initial config: %v", err)
	}

	loader.viper.SetConfigFile(configFile)
	ch := loader.Subscribe()

	if err := os.WriteFile(configFile, []byte("name: [\n"), 0o644); err != nil {
		t.Fatalf("write invalid config: %v", err)
	}

	err := loader.Reload()
	if err == nil {
		t.Fatal("expected reload error")
	}
	if !errors.Is(err, ErrConfigReloadFailed) {
		t.Fatalf("expected ErrConfigReloadFailed, got %v", err)
	}

	select {
	case ev := <-ch:
		if ev.Error == nil {
			t.Fatal("expected error event")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for error event")
	}
}
