package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
)

const manifestFileName = "manifest.json"

type manifest struct {
	Name             string            `json:"name"`
	Description      string            `json:"description"`
	Runtime          string            `json:"runtime"`
	Entrypoint       string            `json:"entrypoint"`
	CacheTTL         string            `json:"cache_ttl"`
	Timeout          string            `json:"timeout"`
	RequiresApproval bool              `json:"requires_approval"`
	Schema           models.JSONSchema `json:"schema"`
}

type toolpack struct {
	manifest   manifest
	rootDir    string
	dir        string
	scriptPath string
	timeout    time.Duration
}

func loadToolpacks(rootDir string) ([]toolpack, error) {
	if strings.TrimSpace(rootDir) == "" {
		return nil, fmt.Errorf("toolpacks dir cannot be empty")
	}

	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve toolpacks dir: %w", err)
	}

	info, err := os.Stat(absRoot)
	if err != nil {
		return nil, fmt.Errorf("failed to access toolpacks dir %q: %w", absRoot, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("toolpacks path %q is not a directory", absRoot)
	}

	var packs []toolpack
	seen := make(map[string]string)

	err = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || d.Name() != manifestFileName {
			return nil
		}

		pack, err := loadToolpack(absRoot, path)
		if err != nil {
			return err
		}
		if prev, ok := seen[pack.manifest.Name]; ok {
			return fmt.Errorf("duplicate tool name %q in %s and %s", pack.manifest.Name, prev, pack.dir)
		}
		seen[pack.manifest.Name] = pack.dir
		packs = append(packs, pack)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(packs) == 0 {
		return nil, fmt.Errorf("no tool manifests found in %s", absRoot)
	}

	sort.Slice(packs, func(i, j int) bool {
		return packs[i].manifest.Name < packs[j].manifest.Name
	})
	return packs, nil
}

func loadToolpack(rootDir, manifestPath string) (toolpack, error) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return toolpack{}, fmt.Errorf("failed to read manifest %s: %w", manifestPath, err)
	}

	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return toolpack{}, fmt.Errorf("failed to parse manifest %s: %w", manifestPath, err)
	}

	dir := filepath.Dir(manifestPath)
	if err := validateManifest(&m, dir); err != nil {
		return toolpack{}, fmt.Errorf("invalid manifest %s: %w", manifestPath, err)
	}

	entrypoint := m.Entrypoint
	scriptPath := filepath.Join(dir, entrypoint)

	info, err := os.Stat(scriptPath)
	if err != nil {
		return toolpack{}, fmt.Errorf("entrypoint %s not found for tool %s: %w", scriptPath, m.Name, err)
	}
	if info.IsDir() {
		return toolpack{}, fmt.Errorf("entrypoint %s for tool %s must be a file", scriptPath, m.Name)
	}

	var timeout time.Duration
	if strings.TrimSpace(m.Timeout) != "" {
		if timeout, err = time.ParseDuration(m.Timeout); err != nil {
			return toolpack{}, fmt.Errorf("invalid timeout %q for tool %s: %w", m.Timeout, m.Name, err)
		}
	}

	return toolpack{
		manifest:   m,
		rootDir:    rootDir,
		dir:        dir,
		scriptPath: scriptPath,
		timeout:    timeout,
	}, nil
}

func validateManifest(m *manifest, dir string) error {
	if m == nil {
		return fmt.Errorf("manifest is nil")
	}

	m.Name = strings.TrimSpace(m.Name)
	m.Description = strings.TrimSpace(m.Description)
	m.Runtime = strings.ToLower(strings.TrimSpace(m.Runtime))
	m.Entrypoint = strings.TrimSpace(m.Entrypoint)
	m.CacheTTL = strings.ToLower(strings.TrimSpace(m.CacheTTL))

	switch {
	case m.Name == "":
		return fmt.Errorf("name is required")
	case m.Description == "":
		return fmt.Errorf("description is required")
	case m.Runtime == "":
		return fmt.Errorf("runtime is required")
	case m.Schema.Type == "":
		return fmt.Errorf("schema.type is required")
	case strings.ToLower(strings.TrimSpace(m.Schema.Type)) != "object":
		return fmt.Errorf("schema.type must be object")
	}

	if _, ok := port.SupportedToolRuntimes[port.ToolRuntime(m.Runtime)]; !ok {
		return fmt.Errorf("unsupported runtime %q", m.Runtime)
	}

	switch m.CacheTTL {
	case "", "none", "short", "medium":
	default:
		return fmt.Errorf("unsupported cache_ttl %q", m.CacheTTL)
	}

	for name, field := range m.Schema.Properties {
		field.Type = strings.TrimSpace(field.Type)
		field.Description = strings.TrimSpace(field.Description)
		if field.Type == "" {
			return fmt.Errorf("schema.properties.%s.type is required", name)
		}
		m.Schema.Properties[name] = field
	}

	if m.Entrypoint == "" {
		m.Entrypoint = "main.py"
	}
	if strings.Contains(m.Entrypoint, "..") {
		return fmt.Errorf("entrypoint must stay inside toolpack dir: %s", dir)
	}
	return nil
}
