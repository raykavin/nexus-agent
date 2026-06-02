package config

import "testing"

func TestToolsConfigGetToolpacksDirDefault(t *testing.T) {
	cfg := toolsConfig{}
	if got := cfg.GetToolpacksDir(); got != defaultToolpacksDir {
		t.Fatalf("expected default toolpacks dir %q, got %q", defaultToolpacksDir, got)
	}
}

func TestToolsConfigGetToolpacksDirCustom(t *testing.T) {
	cfg := toolsConfig{ToolpacksDir: "  ./custom-toolpacks  "}
	if got := cfg.GetToolpacksDir(); got != "./custom-toolpacks" {
		t.Fatalf("expected trimmed toolpacks dir, got %q", got)
	}
}
