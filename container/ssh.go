package container

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/amitb913/silo-mcp/config"
)

// SSHBackend manages a Docker container on a remote host via SSH.
type SSHBackend struct {
	profile       config.Profile
	cfg           *config.Config
	client        *gossh.Client
	containerName string
	imageName     string
}

// NewSSHBackend creates a new SSH backend.
func NewSSHBackend(profile config.Profile, cfg *config.Config) (*SSHBackend, error) {
	name := profile.ContainerName
	if name == "" {
		name = "silo-mcp-remote"
	}
	image := profile.DockerImage
	if image == "" {
		image = profile.Image
	}
	if image == "" {
		image = "silo-mcp-env:latest"
	}

	return &SSHBackend{
		profile:       profile,
		cfg:           cfg,
		containerName: name,
		imageName:     image,
	}, nil
}

// connect establishes an SSH connection if not already connected.
func (s *SSHBackend) connect() error {
	if s.client != nil {
		// Test if connection is still alive
		_, _, err := s.client.SendRequest("keepalive@openssh.com", true, nil)
		if err == nil {
			return nil
		}
		s.client.Close()
		s.client = nil
	}

	var authMethods []gossh.AuthMethod

	// Try key-based auth
	if s.profile.KeyPath != "" {
		keyPath := config.ExpandHome(s.profile.KeyPath)
		key, err := os.ReadFile(keyPath)
		if err != nil {
			return fmt.Errorf("reading SSH key %s: %w", keyPath, err)
		}
		signer, err := gossh.ParsePrivateKey(key)
		if err != nil {
			return fmt.Errorf("parsing SSH key: %w", err)
		}
		authMethods = append(authMethods, gossh.PublicKeys(signer))
	}

	// Try SSH agent
	if socket := os.Getenv("SSH_AUTH_SOCK"); socket != "" {
		conn, err := net.Dial("unix", socket)
		if err == nil {
			// We'd use agent.NewClient here, but keep it simple for now
			_ = conn
			conn.Close()
		}
	}

	// Try default keys
	defaultKeys := []string{"~/.ssh/id_ed25519", "~/.ssh/id_rsa", "~/.ssh/id_ecdsa"}
	for _, kp := range defaultKeys {
		expanded := config.ExpandHome(kp)
		key, err := os.ReadFile(expanded)
		if err != nil {
			continue
		}
		signer, err := gossh.ParsePrivateKey(key)
		if err != nil {
			continue
		}
		authMethods = append(authMethods, gossh.PublicKeys(signer))
	}

	if len(authMethods) == 0 {
		return fmt.Errorf("no SSH authentication methods available (set --key or have keys in ~/.ssh/)")
	}

	port := s.profile.Port
	if port == 0 {
		port = 22
	}
	user := s.profile.User
	if user == "" {
		user = "root"
	}

	sshConfig := &gossh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), // TODO: proper host key checking
		Timeout:         30 * time.Second,
	}

	addr := fmt.Sprintf("%s:%d", s.profile.Host, port)
	client, err := gossh.Dial("tcp", addr, sshConfig)
	if err != nil {
		return fmt.Errorf("SSH dial %s: %w", addr, err)
	}

	s.client = client
	return nil
}

// sshExec runs a command on the remote host via SSH.
func (s *SSHBackend) sshExec(command string) (string, string, int, error) {
	if err := s.connect(); err != nil {
		return "", "", -1, err
	}

	session, err := s.client.NewSession()
	if err != nil {
		return "", "", -1, fmt.Errorf("creating SSH session: %w", err)
	}
	defer session.Close()

	var stdoutBuf, stderrBuf bytes.Buffer
	session.Stdout = &stdoutBuf
	session.Stderr = &stderrBuf

	exitCode := 0
	if err := session.Run(command); err != nil {
		if exitErr, ok := err.(*gossh.ExitError); ok {
			exitCode = exitErr.ExitStatus()
		} else {
			return "", "", -1, fmt.Errorf("running SSH command: %w", err)
		}
	}

	return stdoutBuf.String(), stderrBuf.String(), exitCode, nil
}

// EnsureRunning ensures the remote container is running.
func (s *SSHBackend) EnsureRunning(ctx context.Context) error {
	// Check if container is already running
	stdout, _, _, err := s.sshExec(
		fmt.Sprintf("docker inspect -f '{{.State.Running}}' %s 2>/dev/null", s.containerName))
	if err == nil && strings.TrimSpace(stdout) == "true" {
		return nil
	}

	// Try to start existing container
	_, _, exitCode, err := s.sshExec(fmt.Sprintf("docker start %s 2>/dev/null", s.containerName))
	if err == nil && exitCode == 0 {
		return nil
	}

	// Check if image exists
	_, _, exitCode, err = s.sshExec(fmt.Sprintf("docker image inspect %s >/dev/null 2>&1", s.imageName))
	if err != nil || exitCode != 0 {
		// Build the image on the remote host
		// For remote, we need to transfer the Dockerfile
		return fmt.Errorf("image %s not found on remote host; build it manually or use local docker mode", s.imageName)
	}

	// Create and start container — forward env keys for ALL configured agents
	envFlags := ""
	forwarded := map[string]bool{}
	for _, agentCfg := range s.cfg.Agents {
		for _, key := range agentCfg.EnvKeys {
			if forwarded[key] {
				continue
			}
			if v := os.Getenv(key); v != "" {
				envFlags += fmt.Sprintf(" -e %s=%s", key, v)
				forwarded[key] = true
			}
		}
	}

	cmd := fmt.Sprintf("docker run -d --name %s%s %s sleep infinity",
		s.containerName, envFlags, s.imageName)
	_, stderr, exitCode, err := s.sshExec(cmd)
	if err != nil || exitCode != 0 {
		return fmt.Errorf("creating remote container: %s", stderr)
	}

	return nil
}

// Exec runs a command in the remote container.
func (s *SSHBackend) Exec(ctx context.Context, command string) (*ExecResult, error) {
	// Escape single quotes in the command
	escaped := strings.ReplaceAll(command, "'", "'\\''")
	dockerCmd := fmt.Sprintf("docker exec %s bash -c '%s'", s.containerName, escaped)

	stdout, stderr, exitCode, err := s.sshExec(dockerCmd)
	if err != nil {
		return nil, err
	}

	return &ExecResult{
		Stdout:   stdout,
		Stderr:   stderr,
		ExitCode: exitCode,
	}, nil
}

// CopyTo copies a local file/directory into the remote container.
// Uses SSH + docker cp on the remote host.
func (s *SSHBackend) CopyTo(ctx context.Context, localPath, containerPath string) error {
	localPath = config.ExpandHome(localPath)

	// Use scp to copy to remote host first, then docker cp into container
	// For simplicity, use the scp CLI command
	port := s.profile.Port
	if port == 0 {
		port = 22
	}
	user := s.profile.User
	if user == "" {
		user = "root"
	}

	tmpRemotePath := fmt.Sprintf("/tmp/silo-mcp-sync-%d", time.Now().UnixNano())

	// scp to remote host
	scpArgs := []string{"-r", "-P", fmt.Sprintf("%d", port)}
	if s.profile.KeyPath != "" {
		scpArgs = append(scpArgs, "-i", config.ExpandHome(s.profile.KeyPath))
	}
	scpArgs = append(scpArgs, localPath, fmt.Sprintf("%s@%s:%s", user, s.profile.Host, tmpRemotePath))

	// We don't have ctx-aware exec here, but this is fine for now
	out, err := runLocalCommand("scp", scpArgs...)
	if err != nil {
		return fmt.Errorf("scp to remote: %s: %w", out, err)
	}

	// docker cp from remote host into container
	_, stderr, exitCode, err := s.sshExec(
		fmt.Sprintf("docker cp %s %s:%s && rm -rf %s",
			tmpRemotePath, s.containerName, containerPath, tmpRemotePath))
	if err != nil || exitCode != 0 {
		return fmt.Errorf("docker cp on remote: %s", stderr)
	}

	return nil
}

// CopyFrom copies a path from the remote container to the local filesystem.
func (s *SSHBackend) CopyFrom(ctx context.Context, containerPath, localPath string) error {
	tmpRemotePath := fmt.Sprintf("/tmp/silo-mcp-sync-%d", time.Now().UnixNano())

	// docker cp from container to remote host
	_, stderr, exitCode, err := s.sshExec(
		fmt.Sprintf("docker cp %s:%s %s", s.containerName, containerPath, tmpRemotePath))
	if err != nil || exitCode != 0 {
		return fmt.Errorf("docker cp from container on remote: %s", stderr)
	}

	// scp from remote host to local
	port := s.profile.Port
	if port == 0 {
		port = 22
	}
	user := s.profile.User
	if user == "" {
		user = "root"
	}

	scpArgs := []string{"-r", "-P", fmt.Sprintf("%d", port)}
	if s.profile.KeyPath != "" {
		scpArgs = append(scpArgs, "-i", config.ExpandHome(s.profile.KeyPath))
	}
	scpArgs = append(scpArgs, fmt.Sprintf("%s@%s:%s", user, s.profile.Host, tmpRemotePath), localPath)

	out, err := runLocalCommand("scp", scpArgs...)
	if err != nil {
		return fmt.Errorf("scp from remote: %s: %w", out, err)
	}

	// Clean up temp on remote
	s.sshExec(fmt.Sprintf("rm -rf %s", tmpRemotePath))

	return nil
}

// Stop stops the remote container.
func (s *SSHBackend) Stop(ctx context.Context) error {
	_, stderr, exitCode, err := s.sshExec(fmt.Sprintf("docker stop %s", s.containerName))
	if err != nil || exitCode != 0 {
		return fmt.Errorf("stopping remote container: %s", stderr)
	}
	return nil
}

// Status returns the remote container status.
func (s *SSHBackend) Status(ctx context.Context) (string, error) {
	stdout, _, _, err := s.sshExec(
		fmt.Sprintf("docker inspect -f 'state={{.State.Status}}, image={{.Config.Image}}, id={{.Id}}' %s 2>/dev/null || echo 'not_created'",
			s.containerName))
	if err != nil {
		return "unknown", err
	}
	return strings.TrimSpace(stdout), nil
}

// Restart restarts the remote container.
func (s *SSHBackend) Restart(ctx context.Context) error {
	_, stderr, exitCode, err := s.sshExec(fmt.Sprintf("docker restart %s", s.containerName))
	if err != nil || exitCode != 0 {
		return fmt.Errorf("restarting remote container: %s", stderr)
	}
	return nil
}

// IsRunning checks if the remote container is running.
func (s *SSHBackend) IsRunning(ctx context.Context) (bool, error) {
	stdout, _, _, err := s.sshExec(
		fmt.Sprintf("docker inspect -f '{{.State.Running}}' %s 2>/dev/null", s.containerName))
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(stdout) == "true", nil
}

// runLocalCommand runs a command on the local machine.
func runLocalCommand(name string, args ...string) (string, error) {
	var buf bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}
