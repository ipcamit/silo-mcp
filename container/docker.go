package container

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/amitb913/silo-mcp/config"
)

// DockerBackend manages a local Docker container via the docker CLI.
type DockerBackend struct {
	profile       config.Profile
	cfg           *config.Config
	containerName string
	imageName     string
}

// NewDockerBackend creates a new Docker backend.
func NewDockerBackend(profile config.Profile, cfg *config.Config) (*DockerBackend, error) {
	// Verify docker is available
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, fmt.Errorf("docker CLI not found in PATH: %w", err)
	}

	name := profile.ContainerName
	if name == "" {
		name = "silo-mcp-default"
	}
	image := profile.Image
	if image == "" {
		image = "silo-mcp-env:latest"
	}

	return &DockerBackend{
		profile:       profile,
		cfg:           cfg,
		containerName: name,
		imageName:     image,
	}, nil
}

// docker runs a docker CLI command and returns stdout, stderr, and exit code.
func (d *DockerBackend) docker(ctx context.Context, args ...string) (string, string, int, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return "", stderr.String(), -1, fmt.Errorf("running docker %v: %w", args, err)
		}
	}

	return stdout.String(), stderr.String(), exitCode, nil
}

// EnsureRunning ensures the container is running, building the image and
// creating the container as needed.
func (d *DockerBackend) EnsureRunning(ctx context.Context) error {
	// Check if container already exists and is running
	stdout, _, _, err := d.docker(ctx, "inspect", "-f", "{{.State.Status}}", d.containerName)
	if err == nil {
		state := strings.TrimSpace(stdout)
		if state == "running" {
			return nil
		}
		if state == "exited" || state == "created" || state == "paused" {
			// Start the existing container
			_, stderr, exitCode, err := d.docker(ctx, "start", d.containerName)
			if err != nil || exitCode != 0 {
				return fmt.Errorf("starting existing container: %s", stderr)
			}
			return nil
		}
	}

	// Container doesn't exist — ensure image exists
	if err := d.ensureImage(ctx); err != nil {
		return fmt.Errorf("ensuring image: %w", err)
	}

	// Create and start the container
	if err := d.createContainer(ctx); err != nil {
		return fmt.Errorf("creating container: %w", err)
	}

	return nil
}

// ensureImage checks if the Docker image exists, builds it if not.
func (d *DockerBackend) ensureImage(ctx context.Context) error {
	_, _, exitCode, _ := d.docker(ctx, "image", "inspect", d.imageName)
	if exitCode == 0 {
		return nil // Image exists
	}

	// Image doesn't exist — build it
	return d.buildImage(ctx)
}

// buildImage builds the Docker image from a Dockerfile.
func (d *DockerBackend) buildImage(ctx context.Context) error {
	dockerfilePath := d.profile.Dockerfile

	if dockerfilePath == "" {
		// Check if there's a Dockerfile in the working directory
		if _, err := os.Stat("Dockerfile"); err == nil {
			dockerfilePath = "Dockerfile"
		} else {
			// Write the embedded default Dockerfile to a temp location
			tmpDir, err := os.MkdirTemp("", "silo-mcp-build-*")
			if err != nil {
				return fmt.Errorf("creating temp dir: %w", err)
			}
			defer os.RemoveAll(tmpDir)

			dockerfilePath = filepath.Join(tmpDir, "Dockerfile")
			if err := os.WriteFile(dockerfilePath, []byte(defaultDockerfile), 0644); err != nil {
				return fmt.Errorf("writing temp Dockerfile: %w", err)
			}
		}
	} else {
		dockerfilePath = config.ExpandHome(dockerfilePath)
	}

	absPath, err := filepath.Abs(dockerfilePath)
	if err != nil {
		return fmt.Errorf("resolving Dockerfile path: %w", err)
	}
	buildContext := filepath.Dir(absPath)
	dockerfileRelative := filepath.Base(absPath)

	// Build using docker CLI — stream output to stderr for user visibility
	cmd := exec.CommandContext(ctx, "docker", "build",
		"-t", d.imageName,
		"-f", dockerfileRelative,
		buildContext,
	)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("building docker image: %w", err)
	}

	return nil
}

// createContainer creates and starts a new container.
func (d *DockerBackend) createContainer(ctx context.Context) error {
	args := []string{"run", "-d", "--name", d.containerName}

	// Add environment variables from profile
	for k, v := range d.profile.Env {
		args = append(args, "-e", k+"="+v)
	}

	// Forward LLM API keys from host environment for ALL configured agents
	forwarded := map[string]bool{}
	for _, agentCfg := range d.cfg.Agents {
		for _, key := range agentCfg.EnvKeys {
			if forwarded[key] {
				continue
			}
			if v := os.Getenv(key); v != "" {
				args = append(args, "-e", key+"="+v)
				forwarded[key] = true
			}
		}
	}

	// Add configured mounts
	for _, m := range d.profile.Mounts {
		args = append(args, "-v", m)
	}

	args = append(args, d.imageName, "sleep", "infinity")

	_, stderr, exitCode, runErr := d.docker(ctx, args...)
	if runErr != nil || exitCode != 0 {
		return fmt.Errorf("creating container: %s", stderr)
	}

	return nil
}

// Exec runs a command inside the container.
func (d *DockerBackend) Exec(ctx context.Context, command string) (*ExecResult, error) {
	stdout, stderr, exitCode, err := d.docker(ctx,
		"exec", d.containerName, "bash", "-c", command)
	if err != nil && exitCode == -1 {
		return nil, fmt.Errorf("exec failed: %w", err)
	}

	return &ExecResult{
		Stdout:   stdout,
		Stderr:   stderr,
		ExitCode: exitCode,
	}, nil
}

// CopyTo copies a local file/directory into the container.
func (d *DockerBackend) CopyTo(ctx context.Context, localPath, containerPath string) error {
	localPath = config.ExpandHome(localPath)

	// Ensure parent directory exists in container
	parentDir := filepath.Dir(containerPath)
	d.docker(ctx, "exec", d.containerName, "mkdir", "-p", parentDir)

	// docker cp local -> container
	dest := fmt.Sprintf("%s:%s", d.containerName, containerPath)
	_, stderr, exitCode, err := d.docker(ctx, "cp", localPath, dest)
	if err != nil || exitCode != 0 {
		return fmt.Errorf("docker cp to container: %s", stderr)
	}
	return nil
}

// CopyFrom copies a file/directory from the container to the local filesystem.
func (d *DockerBackend) CopyFrom(ctx context.Context, containerPath, localPath string) error {
	// Ensure local parent directory exists
	if err := os.MkdirAll(filepath.Dir(localPath), 0755); err != nil {
		return fmt.Errorf("creating local dir: %w", err)
	}

	src := fmt.Sprintf("%s:%s", d.containerName, containerPath)
	_, stderr, exitCode, err := d.docker(ctx, "cp", src, localPath)
	if err != nil || exitCode != 0 {
		return fmt.Errorf("docker cp from container: %s", stderr)
	}
	return nil
}

// Stop stops the container.
func (d *DockerBackend) Stop(ctx context.Context) error {
	_, stderr, exitCode, err := d.docker(ctx, "stop", "-t", "30", d.containerName)
	if err != nil || exitCode != 0 {
		return fmt.Errorf("stopping container: %s", stderr)
	}
	return nil
}

// Status returns the container status.
func (d *DockerBackend) Status(ctx context.Context) (string, error) {
	stdout, _, exitCode, err := d.docker(ctx,
		"inspect", "-f",
		`{"state":"{{.State.Status}}","image":"{{.Config.Image}}","id":"{{.Id}}"}`,
		d.containerName)
	if err != nil || exitCode != 0 {
		return "not_created", nil
	}

	var info struct {
		State string `json:"state"`
		Image string `json:"image"`
		ID    string `json:"id"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &info); err != nil {
		return strings.TrimSpace(stdout), nil
	}

	idShort := info.ID
	if len(idShort) > 12 {
		idShort = idShort[:12]
	}
	return fmt.Sprintf("state=%s, image=%s, id=%s", info.State, info.Image, idShort), nil
}

// Restart restarts the container.
func (d *DockerBackend) Restart(ctx context.Context) error {
	_, stderr, exitCode, err := d.docker(ctx, "restart", "-t", "10", d.containerName)
	if err != nil || exitCode != 0 {
		return fmt.Errorf("restarting container: %s", stderr)
	}
	return nil
}

// IsRunning checks if the container is currently running.
func (d *DockerBackend) IsRunning(ctx context.Context) (bool, error) {
	stdout, _, _, err := d.docker(ctx, "inspect", "-f", "{{.State.Running}}", d.containerName)
	if err != nil {
		return false, nil
	}
	return strings.TrimSpace(stdout) == "true", nil
}

// defaultDockerfile is the embedded default Dockerfile content.
var defaultDockerfile = strings.TrimSpace(`
FROM ubuntu:24.04

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update && apt-get install -y \
    build-essential git curl wget vim nano unzip \
    python3 python3-pip python3-venv \
    nodejs npm \
    net-tools iproute2 dnsutils \
    htop tree jq ripgrep fd-find \
    ca-certificates gnupg \
    && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL https://go.dev/dl/go1.23.6.linux-amd64.tar.gz \
    | tar -C /usr/local -xz
ENV PATH="/usr/local/go/bin:/root/go/bin:${PATH}"

RUN npm install -g @anthropic-ai/claude-code

RUN go install github.com/opencode-ai/opencode@latest

RUN git config --global user.name "silo-mcp" && \
    git config --global user.email "silo-mcp@local" && \
    git config --global init.defaultBranch main

WORKDIR /workspace

CMD ["sleep", "infinity"]
`)
