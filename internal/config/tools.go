package config

import (
	"strings"

	"github.com/raykavin/nexus/internal/port"
)

const defaultToolpacksDir = "./toolpacks"

type toolsConfig struct {
	ToolpacksDir string `mapstructure:"toolpacks_dir"`
}

var _ port.ToolsConfigProvider = toolsConfig{}

// GetToolpacksDir implements [port.ToolsConfigProvider].
func (t toolsConfig) GetToolpacksDir() string {
	if dir := strings.TrimSpace(t.ToolpacksDir); dir != "" {
		return dir
	}
	return defaultToolpacksDir
}
