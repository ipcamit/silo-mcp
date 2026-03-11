package sync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/amitb913/silo-mcp/config"
	"github.com/amitb913/silo-mcp/container"
)

// Syncer handles file synchronization between host and container.
type Syncer struct {
	manager  *container.Manager
	excludes []string
}

// NewSyncer creates a new file syncer.
func NewSyncer(manager *container.Manager, cfg *config.Config) *Syncer {
	return &Syncer{
		manager:  manager,
		excludes: cfg.Sync.DefaultExcludes,
	}
}

// SyncToContainer copies local files into the container workspace.
// It creates a git commit in the container so we can diff later.
func (s *Syncer) SyncToContainer(ctx context.Context, localPaths []string, containerWorkspace string, extraExcludes []string) error {
	if containerWorkspace == "" {
		containerWorkspace = "/workspace"
	}

	// Ensure workspace exists and is a git repo
	initCmd := fmt.Sprintf(
		"rm -rf %s/* %s/.* 2>/dev/null; mkdir -p %s && cd %s && git init",
		containerWorkspace, containerWorkspace, containerWorkspace, containerWorkspace)
	if _, err := s.manager.Exec(ctx, initCmd); err != nil {
		return fmt.Errorf("initializing workspace: %w", err)
	}

	allExcludes := append(s.excludes, extraExcludes...)

	for _, localPath := range localPaths {
		expanded := config.ExpandHome(localPath)
		absPath, err := filepath.Abs(expanded)
		if err != nil {
			return fmt.Errorf("resolving path %s: %w", localPath, err)
		}

		info, err := os.Stat(absPath)
		if err != nil {
			return fmt.Errorf("stat %s: %w", absPath, err)
		}

		if info.IsDir() {
			if err := s.syncDir(ctx, absPath, containerWorkspace, allExcludes); err != nil {
				return fmt.Errorf("syncing directory %s: %w", absPath, err)
			}
		} else {
			destPath := filepath.Join(containerWorkspace, filepath.Base(absPath))
			if err := s.manager.CopyTo(ctx, absPath, destPath); err != nil {
				return fmt.Errorf("copying file %s: %w", absPath, err)
			}
		}
	}

	// Create initial git commit so we can diff later
	commitCmd := fmt.Sprintf(
		"cd %s && git add -A && git commit -m 'initial sync' --allow-empty",
		containerWorkspace)
	if _, err := s.manager.Exec(ctx, commitCmd); err != nil {
		return fmt.Errorf("creating initial commit: %w", err)
	}

	return nil
}

// syncDir copies a directory to the container, respecting excludes.
// It creates a temp directory with filtered contents, then copies that.
func (s *Syncer) syncDir(ctx context.Context, localDir, containerWorkspace string, excludes []string) error {
	// Create a temp directory with filtered files
	tmpDir, err := os.MkdirTemp("", "silo-mcp-sync-*")
	if err != nil {
		return fmt.Errorf("creating temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	// Walk the source directory and copy non-excluded files
	err = filepath.Walk(localDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relPath, _ := filepath.Rel(localDir, path)

		// Check excludes
		for _, exc := range excludes {
			// Check if any path component matches the exclude
			parts := strings.Split(relPath, string(os.PathSeparator))
			for _, part := range parts {
				matched, _ := filepath.Match(exc, part)
				if matched {
					if info.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
			}
		}

		destPath := filepath.Join(tmpDir, relPath)

		if info.IsDir() {
			return os.MkdirAll(destPath, info.Mode())
		}

		// Copy file
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			return fmt.Errorf("creating dir for %s: %w", destPath, err)
		}
		return os.WriteFile(destPath, data, info.Mode())
	})
	if err != nil {
		return fmt.Errorf("filtering files: %w", err)
	}

	// Copy the filtered temp dir contents into the container workspace
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return fmt.Errorf("reading temp dir: %w", err)
	}

	for _, entry := range entries {
		srcPath := filepath.Join(tmpDir, entry.Name())
		dstPath := filepath.Join(containerWorkspace, entry.Name())
		if err := s.manager.CopyTo(ctx, srcPath, dstPath); err != nil {
			return fmt.Errorf("copying %s to container: %w", entry.Name(), err)
		}
	}

	return nil
}

// GetDiff returns the git diff of changes made in the container workspace.
func (s *Syncer) GetDiff(ctx context.Context, containerWorkspace string) (string, error) {
	if containerWorkspace == "" {
		containerWorkspace = "/workspace"
	}

	// Stage all changes and get diff against the initial commit
	result, err := s.manager.Exec(ctx, fmt.Sprintf(
		"cd %s && git add -A && git diff --cached HEAD",
		containerWorkspace))
	if err != nil {
		return "", fmt.Errorf("getting diff: %w", err)
	}
	return result.Stdout, nil
}

// GetChangedFiles returns a list of files that were changed in the container.
func (s *Syncer) GetChangedFiles(ctx context.Context, containerWorkspace string) (added, modified, deleted []string, err error) {
	if containerWorkspace == "" {
		containerWorkspace = "/workspace"
	}

	result, execErr := s.manager.Exec(ctx, fmt.Sprintf(
		"cd %s && git add -A && git diff --cached --name-status HEAD",
		containerWorkspace))
	if execErr != nil {
		return nil, nil, nil, fmt.Errorf("getting changed files: %w", execErr)
	}

	for _, line := range strings.Split(result.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		status := parts[0]
		file := parts[1]

		switch {
		case strings.HasPrefix(status, "A"):
			added = append(added, file)
		case strings.HasPrefix(status, "M"):
			modified = append(modified, file)
		case strings.HasPrefix(status, "D"):
			deleted = append(deleted, file)
		}
	}

	return added, modified, deleted, nil
}

// SyncFromContainer copies files from the container back to local.
func (s *Syncer) SyncFromContainer(ctx context.Context, containerPath, localPath string) error {
	return s.manager.CopyFrom(ctx, containerPath, localPath)
}
