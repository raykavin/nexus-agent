package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/port"
)

var (
	pythonBinaryOnce sync.Once
	pythonBinaryPath string
	pythonBinaryErr  error
)

func resolvePythonBinary() (string, error) {
	pythonBinaryOnce.Do(func() {
		var candidates []string
		if custom := strings.TrimSpace(os.Getenv("TOOLPACKS_PYTHON_BIN")); custom != "" {
			candidates = append(candidates, custom)
		}
		candidates = append(candidates, "python3", "python")

		for _, candidate := range candidates {
			if path, err := exec.LookPath(candidate); err == nil {
				pythonBinaryPath = path
				return
			}
		}
		pythonBinaryErr = errors.New("python runtime not found; set TOOLPACKS_PYTHON_BIN or install python3")
	})

	return pythonBinaryPath, pythonBinaryErr
}

func buildPythonDefinition(pack toolpack, log port.Logger) agent.Definition {
	handler := func(ctx context.Context, input string) (string, error) {
		return runPythonTool(ctx, pack, input)
	}

	tool := agent.NewAppTool(
		pack.manifest.Name,
		pack.manifest.Description,
		pack.manifest.Schema,
		handler,
		log,
	)

	return agent.Definition{
		Tool:             tool,
		Schema:           pack.manifest.Schema,
		Description:      pack.manifest.Description,
		RequiresApproval: pack.manifest.RequiresApproval,
	}
}

func runPythonTool(ctx context.Context, pack toolpack, input string) (string, error) {
	pythonBin, err := resolvePythonBinary()
	if err != nil {
		return "", err
	}

	if strings.TrimSpace(input) == "" {
		input = "{}"
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if pack.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, pack.timeout)
		defer cancel()
	}

	// P1: attempt pool-based execution; fall back to legacy subprocess on error.
	pool, poolErr := getOrCreatePool(pythonBin, pack.rootDir)
	if poolErr == nil && pool != nil {
		out, poolRunErr := pool.Run(runCtx, pack.scriptPath, pack.dir, input, pythonBin, pack.rootDir)
		if poolRunErr == nil {
			return out, nil
		}
		// Pool call failed , fall through to the legacy per-call subprocess.
	}

	return runPythonToolLegacy(runCtx, pack, pythonBin, input)
}

// runPythonToolLegacy spawns a dedicated Python subprocess for a single tool
// invocation. This is the original behaviour used as a fallback when the
// persistent worker pool is unavailable or encounters an error.
func runPythonToolLegacy(ctx context.Context, pack toolpack, pythonBin, input string) (string, error) {
	cmd := exec.CommandContext(ctx, pythonBin, pack.scriptPath)
	cmd.Dir = pack.dir
	cmd.Stdin = strings.NewReader(strings.TrimSpace(input))
	cmd.Env = buildPythonEnv(pack.rootDir, pack.dir)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("tool %s timed out or was canceled: %w", pack.manifest.Name, ctx.Err())
		}
		stderrText := strings.TrimSpace(stderr.String())
		if stderrText == "" {
			stderrText = err.Error()
		}
		return "", fmt.Errorf("tool %s failed: %s", pack.manifest.Name, stderrText)
	}

	output := strings.TrimSpace(stdout.String())
	if output == "" {
		return "", fmt.Errorf("tool %s returned empty output", pack.manifest.Name)
	}
	if !json.Valid([]byte(output)) {
		return "", fmt.Errorf("tool %s returned invalid JSON", pack.manifest.Name)
	}
	return output, nil
}

func buildPythonEnv(rootDir, toolDir string) []string {
	env := append([]string(nil), os.Environ()...)
	return append(env,
		"TOOLPACK_ROOT="+rootDir,
		"TOOLPACK_DIR="+toolDir,
		"PYTHONPATH="+composePythonPath(rootDir, os.Getenv("PYTHONPATH")),
	)
}

func composePythonPath(rootDir, current string) string {
	parts := []string{rootDir}
	if current = strings.TrimSpace(current); current != "" {
		parts = append(parts, current)
	}
	return strings.Join(parts, string(os.PathListSeparator))
}
