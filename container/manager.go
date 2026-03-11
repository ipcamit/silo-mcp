package container

import (
	"context"
	"fmt"

	"github.com/amitb913/silo-mcp/config"
)

// ExecResult holds the result of a command execution inside a container.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Backend is the interface for container execution backends.
type Backend interface {
	// EnsureRunning makes sure the container exists and is running.
	// It builds the image if needed, creates/starts the container.
	EnsureRunning(ctx context.Context) error

	// Exec runs a command inside the container and returns the result.
	Exec(ctx context.Context, command string) (*ExecResult, error)

	// CopyTo copies a local path into the container at the given destination.
	CopyTo(ctx context.Context, localPath, containerPath string) error

	// CopyFrom copies a path from the container to a local destination.
	CopyFrom(ctx context.Context, containerPath, localPath string) error

	// Stop stops the container.
	Stop(ctx context.Context) error

	// Status returns a human-readable status of the container.
	Status(ctx context.Context) (string, error)

	// Restart restarts the container.
	Restart(ctx context.Context) error

	// IsRunning returns true if the container is currently running.
	IsRunning(ctx context.Context) (bool, error)
}

// Manager manages the container lifecycle and delegates to a Backend.
type Manager struct {
	backend Backend
	profile config.Profile
	cfg     *config.Config
	ready   bool
}

// NewManager creates a new container manager for the given config.
func NewManager(cfg *config.Config) (*Manager, error) {
	profile, err := cfg.ActiveProfile()
	if err != nil {
		return nil, err
	}

	var backend Backend
	switch profile.Mode {
	case "docker", "":
		backend, err = NewDockerBackend(profile, cfg)
		if err != nil {
			return nil, fmt.Errorf("creating docker backend: %w", err)
		}
	case "ssh":
		backend, err = NewSSHBackend(profile, cfg)
		if err != nil {
			return nil, fmt.Errorf("creating ssh backend: %w", err)
		}
	default:
		return nil, fmt.Errorf("unknown backend mode: %s", profile.Mode)
	}

	return &Manager{
		backend: backend,
		profile: profile,
		cfg:     cfg,
	}, nil
}

// EnsureReady ensures the container is running, starting/building as needed.
func (m *Manager) EnsureReady(ctx context.Context) error {
	if m.ready {
		running, err := m.backend.IsRunning(ctx)
		if err == nil && running {
			return nil
		}
	}

	if err := m.backend.EnsureRunning(ctx); err != nil {
		return fmt.Errorf("ensuring container is running: %w", err)
	}
	m.ready = true
	return nil
}

// Exec runs a command, ensuring the container is ready first.
func (m *Manager) Exec(ctx context.Context, command string) (*ExecResult, error) {
	if err := m.EnsureReady(ctx); err != nil {
		return nil, err
	}
	return m.backend.Exec(ctx, command)
}

// CopyTo copies files into the container.
func (m *Manager) CopyTo(ctx context.Context, localPath, containerPath string) error {
	if err := m.EnsureReady(ctx); err != nil {
		return err
	}
	return m.backend.CopyTo(ctx, localPath, containerPath)
}

// CopyFrom copies files from the container.
func (m *Manager) CopyFrom(ctx context.Context, containerPath, localPath string) error {
	if err := m.EnsureReady(ctx); err != nil {
		return err
	}
	return m.backend.CopyFrom(ctx, containerPath, localPath)
}

// Stop stops the container.
func (m *Manager) Stop(ctx context.Context) error {
	m.ready = false
	return m.backend.Stop(ctx)
}

// Status returns the container status.
func (m *Manager) Status(ctx context.Context) (string, error) {
	return m.backend.Status(ctx)
}

// Restart restarts the container.
func (m *Manager) Restart(ctx context.Context) error {
	m.ready = false
	if err := m.backend.Restart(ctx); err != nil {
		return err
	}
	m.ready = true
	return nil
}

// Backend returns the underlying backend for direct access.
func (m *Manager) Backend() Backend {
	return m.backend
}

// Profile returns the active profile.
func (m *Manager) Profile() config.Profile {
	return m.profile
}

// Config returns the full config.
func (m *Manager) Config() *config.Config {
	return m.cfg
}


