package config

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config is the top-level configuration.
type Config struct {
	DefaultProfile string                 `json:"default_profile"`
	DefaultAgent   string                 `json:"default_agent"`
	Profiles       map[string]Profile     `json:"profiles"`
	Agents         map[string]AgentConfig `json:"agents"`
	Sync           SyncConfig             `json:"sync"`
}

// Profile defines a connection target (local docker or remote ssh).
type Profile struct {
	Mode          string            `json:"mode"` // "docker" or "ssh"
	Image         string            `json:"image"`
	Dockerfile    string            `json:"dockerfile"`
	ContainerName string            `json:"container_name"`
	Mounts        []string          `json:"mounts"`
	Env           map[string]string `json:"env"`

	// SSH-specific fields
	Host    string `json:"host"`
	User    string `json:"user"`
	Port    int    `json:"port"`
	KeyPath string `json:"key_path"`

	// Docker-specific fields
	DockerImage string `json:"docker_image"`
}

// AgentConfig defines how to launch a remote AI agent.
type AgentConfig struct {
	Command   string   `json:"command"`
	Args      []string `json:"args"`
	AuthDirs  []string `json:"auth_dirs"`
	CacheDirs []string `json:"cache_dirs"`
	EnvKeys   []string `json:"env_keys"`
}

// SyncConfig defines file synchronization settings.
type SyncConfig struct {
	DefaultExcludes []string `json:"default_excludes"`
}

// CLIFlags holds command-line flag values that override config.
type CLIFlags struct {
	Profile    string
	Agent      string
	Host       string
	User       string
	KeyPath    string
	Image      string
	Dockerfile string
	ConfigPath string
}

// ParseFlags parses CLI flags and returns them.
func ParseFlags() *CLIFlags {
	f := &CLIFlags{}
	flag.StringVar(&f.Profile, "profile", "", "Config profile to use")
	flag.StringVar(&f.Agent, "agent", "", `AI agent: "claude" or "opencode"`)
	flag.StringVar(&f.Host, "host", "", "Remote SSH host (overrides profile)")
	flag.StringVar(&f.User, "user", "", "Remote SSH user (overrides profile)")
	flag.StringVar(&f.KeyPath, "key", "", "SSH key path (overrides profile)")
	flag.StringVar(&f.Image, "image", "", "Docker image (overrides profile)")
	flag.StringVar(&f.Dockerfile, "dockerfile", "", "Path to custom Dockerfile")
	flag.StringVar(&f.ConfigPath, "config", "", "Config file path")
	flag.Parse()
	return f
}

// DefaultConfig returns the built-in default configuration.
func DefaultConfig() *Config {
	return &Config{
		DefaultProfile: "local",
		DefaultAgent:   "claude",
		Profiles: map[string]Profile{
			"local": {
				Mode:          "docker",
				Image:         "silo-mcp-env:latest",
				ContainerName: "silo-mcp-default",
				Env:           map[string]string{},
				Mounts:        []string{},
			},
		},
		Agents: map[string]AgentConfig{
			"claude": {
				Command: "claude",
				Args:    []string{"-p", "--output-format", "json", "--max-turns", "50", "--permission-mode", "auto"},
				AuthDirs: []string{
					"~/.claude",
				},
				CacheDirs: []string{
					"~/.cache/claude",
				},
				EnvKeys: []string{"ANTHROPIC_API_KEY"},
			},
			"opencode": {
				Command: "opencode",
				Args:    []string{},
				AuthDirs: []string{
					"~/.opencode",
					"~/.config/opencode",
				},
				CacheDirs: []string{
					"~/.cache/opencode",
				},
				EnvKeys: []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY"},
			},
		},
		Sync: SyncConfig{
			DefaultExcludes: []string{
				".git",
				"node_modules",
				"__pycache__",
				".venv",
				"vendor",
				".DS_Store",
				".idea",
				".vscode",
			},
		},
	}
}

// Load loads configuration from file, overlays env vars, then CLI flags.
func Load(flags *CLIFlags) (*Config, error) {
	cfg := DefaultConfig()

	// Determine config file path
	configPath := flags.ConfigPath
	if configPath == "" {
		configPath = os.Getenv("SILO_MCP_CONFIG")
	}
	if configPath == "" {
		home, err := os.UserHomeDir()
		if err == nil {
			candidates := []string{
				filepath.Join(home, ".config", "silo-mcp", "config.json"),
				filepath.Join(home, ".silo-mcp.json"),
				"silo-mcp.json",
			}
			for _, c := range candidates {
				if _, err := os.Stat(c); err == nil {
					configPath = c
					break
				}
			}
		}
	}

	// Load config file if found
	if configPath != "" {
		data, err := os.ReadFile(configPath)
		if err != nil {
			return nil, fmt.Errorf("reading config file %s: %w", configPath, err)
		}
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parsing config file %s: %w", configPath, err)
		}
	}

	// Overlay environment variables
	if v := os.Getenv("SILO_MCP_PROFILE"); v != "" && flags.Profile == "" {
		flags.Profile = v
	}
	if v := os.Getenv("SILO_MCP_AGENT"); v != "" && flags.Agent == "" {
		flags.Agent = v
	}
	if v := os.Getenv("SILO_MCP_HOST"); v != "" && flags.Host == "" {
		flags.Host = v
	}
	if v := os.Getenv("SILO_MCP_USER"); v != "" && flags.User == "" {
		flags.User = v
	}
	if v := os.Getenv("SILO_MCP_IMAGE"); v != "" && flags.Image == "" {
		flags.Image = v
	}
	if v := os.Getenv("SILO_MCP_KEY"); v != "" && flags.KeyPath == "" {
		flags.KeyPath = v
	}

	// Apply CLI flag overrides
	if flags.Profile != "" {
		cfg.DefaultProfile = flags.Profile
	}
	if flags.Agent != "" {
		cfg.DefaultAgent = flags.Agent
	}

	// If --host is provided, create/override an ad-hoc SSH profile
	if flags.Host != "" {
		user := flags.User
		if user == "" {
			user = "root"
		}
		port := 22
		keyPath := flags.KeyPath
		image := flags.Image
		if image == "" {
			image = "silo-mcp-env:latest"
		}
		cfg.Profiles["_adhoc"] = Profile{
			Mode:          "ssh",
			Host:          flags.Host,
			User:          user,
			Port:          port,
			KeyPath:       keyPath,
			DockerImage:   image,
			ContainerName: "silo-mcp-remote",
			Env:           map[string]string{},
		}
		cfg.DefaultProfile = "_adhoc"
	}

	// Apply image/dockerfile overrides to the active profile
	profileName := cfg.DefaultProfile
	if p, ok := cfg.Profiles[profileName]; ok {
		if flags.Image != "" {
			p.Image = flags.Image
		}
		if flags.Dockerfile != "" {
			p.Dockerfile = flags.Dockerfile
		}
		cfg.Profiles[profileName] = p
	}

	return cfg, nil
}

// ActiveProfile returns the currently selected profile.
func (c *Config) ActiveProfile() (Profile, error) {
	p, ok := c.Profiles[c.DefaultProfile]
	if !ok {
		return Profile{}, fmt.Errorf("profile %q not found in config", c.DefaultProfile)
	}
	return p, nil
}

// ActiveAgent returns the currently selected agent config.
func (c *Config) ActiveAgent() (AgentConfig, error) {
	a, ok := c.Agents[c.DefaultAgent]
	if !ok {
		return AgentConfig{}, fmt.Errorf("agent %q not found in config", c.DefaultAgent)
	}
	return a, nil
}

// ExpandHome expands ~ to the user's home directory.
func ExpandHome(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		return filepath.Join(home, path[2:])
	}
	return path
}
