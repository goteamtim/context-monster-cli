package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const toolTimeout = 30 * time.Second

// Load scans dir for subdirectories that contain a manifest.json and returns
// the parsed tools. Directories without a manifest are silently skipped.
func Load(dir string) ([]Tool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot read tools directory %q: %w", dir, err)
	}

	var result []Tool
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		manifestPath := filepath.Join(dir, entry.Name(), "manifest.json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			continue // not a tool directory — skip silently
		}

		var m Manifest
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, fmt.Errorf("invalid manifest at %s: %w", manifestPath, err)
		}

		agentsPath := filepath.Join(dir, entry.Name(), "AGENTS.md")
		if agentsContent, err := os.ReadFile(agentsPath); err == nil {
			m.Description = string(agentsContent)
		}

		result = append(result, Tool{
			Manifest: m,
			Dir:      filepath.Join(dir, entry.Name()),
		})
	}

	return result, nil
}

// FindByName returns the first Tool whose manifest name matches, plus a found bool.
func FindByName(toolList []Tool, name string) (Tool, bool) {
	for _, t := range toolList {
		if t.Manifest.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// Execute runs a tool's command with the provided JSON arguments and returns
// the trimmed stdout. A context deadline of toolTimeout is applied automatically.
// allowedPaths is forwarded as CM_ALLOWED_PATHS so shell-script tools can
// enforce the same restrictions; pass nil for unrestricted access.
func Execute(ctx context.Context, tool Tool, argsJSON json.RawMessage, allowedPaths []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	parts := strings.Fields(tool.Manifest.Command)
	if len(parts) == 0 {
		return "", fmt.Errorf("tool %q has an empty command", tool.Manifest.Name)
	}

	// Resolve the binary path relative to the tool directory when it starts with "."
	binary := parts[0]
	if strings.HasPrefix(binary, ".") {
		binary = filepath.Join(tool.Dir, binary)
	}

	// Append the JSON args string as the final positional argument
	cmdArgs := make([]string, len(parts)-1, len(parts))
	copy(cmdArgs, parts[1:])
	cmdArgs = append(cmdArgs, string(argsJSON))

	cmd := exec.CommandContext(ctx, binary, cmdArgs...)
	// Do not set cmd.Dir — tools inherit the agent's working directory so that
	// relative paths in tool arguments resolve correctly from the user's CWD.
	// Inject the tools root so meta-tools like build_tool can locate it even
	// under go run, where os.Executable() returns a temp path.
	cmd.Env = append(os.Environ(), fmt.Sprintf("CM_TOOLS_DIR=%s", filepath.Dir(tool.Dir)))
	if len(allowedPaths) > 0 {
		cmd.Env = append(cmd.Env, fmt.Sprintf("CM_ALLOWED_PATHS=%s", strings.Join(allowedPaths, ",")))
	}

	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("tool %q timed out after %s", tool.Manifest.Name, toolTimeout)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", fmt.Errorf("tool %q failed: %s", tool.Manifest.Name, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", fmt.Errorf("tool %q failed: %w", tool.Manifest.Name, err)
	}

	return strings.TrimSpace(string(out)), nil
}
