package container

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/amitb913/silo-mcp/config"
)

// AuthInjector handles copying auth/cache directories into the container.
// This is one-way only — we copy in but never copy back.
type AuthInjector struct {
	manager *Manager
	agent   config.AgentConfig
}

// NewAuthInjector creates a new auth injector.
func NewAuthInjector(manager *Manager, agent config.AgentConfig) *AuthInjector {
	return &AuthInjector{
		manager: manager,
		agent:   agent,
	}
}

// Inject copies all auth and cache directories into the container,
// and writes API key environment variables into /root/.silo-mcp-env
// so they can be sourced before running agents.
func (a *AuthInjector) Inject(ctx context.Context) error {
	var errs []string

	// Copy auth directories (e.g., ~/.claude, ~/.opencode, ~/.config/opencode)
	for _, dir := range a.agent.AuthDirs {
		if err := a.copyDirIfExists(ctx, dir); err != nil {
			errs = append(errs, fmt.Sprintf("auth dir %s: %v", dir, err))
		}
	}

	// Copy cache directories (e.g., ~/.cache/claude, ~/.cache/opencode)
	for _, dir := range a.agent.CacheDirs {
		if err := a.copyDirIfExists(ctx, dir); err != nil {
			errs = append(errs, fmt.Sprintf("cache dir %s: %v", dir, err))
		}
	}

	// Write API key env vars into the container as /root/.silo-mcp-env
	// This file is sourced before running agents so they get the keys
	// even if the container was created without them.
	if err := a.writeEnvFile(ctx); err != nil {
		errs = append(errs, fmt.Sprintf("env file: %v", err))
	}

	// Check that at least one auth method is available
	hasAuth := a.hasAuthDirs() || a.hasEnvKeys()
	if !hasAuth {
		return fmt.Errorf(
			"no authentication available for agent %q. "+
				"Either log in locally (e.g., 'claude login') or set API key env vars (%v)",
			a.agent.Command, a.agent.EnvKeys)
	}

	if len(errs) > 0 {
		// Non-fatal: log warnings but don't fail
		// Some dirs may not exist and that's fine
		return nil
	}

	return nil
}

// writeEnvFile writes all available API keys into /root/.silo-mcp-env
// inside the container. Agent runners source this before launching.
func (a *AuthInjector) writeEnvFile(ctx context.Context) error {
	var lines []string
	for _, key := range a.agent.EnvKeys {
		if v := os.Getenv(key); v != "" {
			// Escape single quotes in the value
			escaped := fmt.Sprintf("export %s='%s'", key, escapeShellValue(v))
			lines = append(lines, escaped)
		}
	}

	if len(lines) == 0 {
		// Still create an empty file so sourcing it doesn't fail
		_, err := a.manager.Exec(ctx, "touch /root/.silo-mcp-env")
		return err
	}

	content := ""
	for _, l := range lines {
		content += l + "\n"
	}

	cmd := fmt.Sprintf("cat > /root/.silo-mcp-env << 'DMCP_ENV_EOF'\n%sDMCP_ENV_EOF\nchmod 600 /root/.silo-mcp-env", content)
	_, err := a.manager.Exec(ctx, cmd)
	return err
}

// escapeShellValue escapes single quotes for use in shell strings.
func escapeShellValue(s string) string {
	result := ""
	for _, c := range s {
		if c == '\'' {
			result += "'\\'''"
		} else {
			result += string(c)
		}
	}
	return result
}

// copyDirIfExists copies a directory from the host into the container
// at the corresponding location under /root/.
func (a *AuthInjector) copyDirIfExists(ctx context.Context, dir string) error {
	expanded := config.ExpandHome(dir)

	info, err := os.Stat(expanded)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // Not an error — directory simply doesn't exist
		}
		return fmt.Errorf("stat %s: %w", expanded, err)
	}
	if !info.IsDir() {
		return nil
	}

	// Determine the container destination path.
	// We map ~/X to /root/X inside the container.
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("getting home dir: %w", err)
	}

	relPath, err := filepath.Rel(home, expanded)
	if err != nil {
		// If we can't make it relative to home, use the dir as-is
		relPath = filepath.Base(expanded)
	}
	containerPath := filepath.Join("/root", relPath)

	return a.manager.CopyTo(ctx, expanded, containerPath)
}

// hasAuthDirs checks if any of the agent's auth directories exist on the host.
func (a *AuthInjector) hasAuthDirs() bool {
	for _, dir := range a.agent.AuthDirs {
		expanded := config.ExpandHome(dir)
		if _, err := os.Stat(expanded); err == nil {
			return true
		}
	}
	return false
}

// hasEnvKeys checks if any of the agent's API key env vars are set.
func (a *AuthInjector) hasEnvKeys() bool {
	for _, key := range a.agent.EnvKeys {
		if os.Getenv(key) != "" {
			return true
		}
	}
	return false
}

// AuthStatus returns a human-readable summary of what auth is available.
func (a *AuthInjector) AuthStatus() string {
	var available []string
	var missing []string

	for _, dir := range a.agent.AuthDirs {
		expanded := config.ExpandHome(dir)
		if _, err := os.Stat(expanded); err == nil {
			available = append(available, fmt.Sprintf("dir:%s", dir))
		} else {
			missing = append(missing, fmt.Sprintf("dir:%s", dir))
		}
	}

	for _, dir := range a.agent.CacheDirs {
		expanded := config.ExpandHome(dir)
		if _, err := os.Stat(expanded); err == nil {
			available = append(available, fmt.Sprintf("cache:%s", dir))
		} else {
			missing = append(missing, fmt.Sprintf("cache:%s", dir))
		}
	}

	for _, key := range a.agent.EnvKeys {
		if os.Getenv(key) != "" {
			available = append(available, fmt.Sprintf("env:%s", key))
		} else {
			missing = append(missing, fmt.Sprintf("env:%s (not set)", key))
		}
	}

	return fmt.Sprintf("available=[%s], missing=[%s]",
		joinOrNone(available), joinOrNone(missing))
}

func joinOrNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	result := s[0]
	for _, v := range s[1:] {
		result += ", " + v
	}
	return result
}
