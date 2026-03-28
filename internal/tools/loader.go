package tools

import (
	"context"
	"strings"

	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/port"
)

const defaultToolpacksDir = "./toolpacks"

// LoadDefinitions discovers and loads all toolpack definitions from the configured
// root directory, returning the tool definitions and their cache TTL policy.
func LoadDefinitions(
	_ context.Context,
	cfg port.ToolsConfigProvider,
	log port.Logger,
) ([]agent.Definition, agent.CacheTTLPolicy, error) {
	rootDir := defaultToolpacksDir
	if cfg != nil && strings.TrimSpace(cfg.GetToolpacksDir()) != "" {
		rootDir = cfg.GetToolpacksDir()
	}

	packs, err := loadToolpacks(rootDir)
	if err != nil {
		return nil, agent.CacheTTLPolicy{}, err
	}

	defs := make([]agent.Definition, 0, len(packs))
	policy := agent.CacheTTLPolicy{
		ShortTools:  make(map[string]struct{}),
		MediumTools: make(map[string]struct{}),
	}

	for _, pack := range packs {
		defs = append(defs, buildPythonDefinition(pack, log))
		switch pack.manifest.CacheTTL {
		case "short":
			policy.ShortTools[pack.manifest.Name] = struct{}{}
		case "medium":
			policy.MediumTools[pack.manifest.Name] = struct{}{}
		}
	}

	return defs, policy, nil
}
