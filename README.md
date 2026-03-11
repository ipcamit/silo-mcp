# silo-mcp

An MCP (Model Context Protocol) server that lets your local AI agent **delegate tasks to a remote AI agent** running inside an isolated Docker container. The remote agent works autonomously with full root access -- installs dependencies, edits code, runs tests -- and returns a clean diff + summary of everything it changed.

Think of it as a sandboxed execution environment for dangerous, experimental, or dependency-heavy work that you don't want polluting your local machine.

```
YOU --> LOCAL AI AGENT (opencode, claude code, etc.)
              |
              | MCP (stdio)
              v
        silo-mcp (runs locally)
              |
              |  1. Copies your files into container
              |  2. Injects auth credentials
              |  3. Launches remote AI agent
              |  4. Collects diff + summary
              |
              v
        DOCKER CONTAINER (Ubuntu 24.04, root)
              |
              v
        REMOTE AI AGENT (claude code / opencode)
              Works autonomously, returns results
```

## Quick Start

### Claude Code

Add to your project's `.mcp.json` (or `~/.claude/settings.json` for global):

```json
{
  "mcpServers": {
    "silo-mcp": {
      "command": "silo-mcp"
    }
  }
}
```

Then ask Claude Code:

```
Use delegate_task to fix the failing tests in ./src/auth/
```

### opencode

Add to your `opencode.json` (project-level or `~/.config/opencode/opencode.json`):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "silo-mcp": {
      "type": "local",
      "command": ["silo-mcp"],
      "enabled": true
    }
  }
}
```

Then ask opencode:

```
Use the delegate_task tool to refactor the auth module to use JWT
```

That's it. silo-mcp auto-builds the container image on first use, handles auth forwarding, and manages permissions inside the container automatically.

---

## Features

- **One-shot task delegation** -- single `delegate_task` tool handles the entire workflow
- **20 low-level tools** for fine-grained remote control (shell, files, search, packages, processes, network)
- **Sub-agent support** -- configure as a Claude Code sub-agent or opencode agent for automatic delegation
- **Auto-provisions containers** -- builds image from Dockerfile if it doesn't exist
- **Auth forwarding** -- copies `~/.claude`, `~/.opencode`, and cache directories into the container. Falls back to API key environment variables
- **Automatic permission handling** -- configures both Claude Code (`--permission-mode auto`) and opencode (`"permission": "allow"`) so the remote agent can work autonomously without interactive prompts
- **Two backends** -- local Docker (`docker exec`) and remote SSH
- **Git-based diffing** -- creates a commit before the agent runs, diffs against it after
- **Zero config for local use** -- works out of the box with defaults

## Requirements

- **Go 1.23+** (to build)
- **Docker** (must be running and accessible via `docker` CLI)
- An AI agent that supports MCP: [Claude Code](https://docs.anthropic.com/en/docs/claude-code), [opencode](https://github.com/anomalyco/opencode), or any MCP-compatible client

## Installation

### Build from source

```bash
git clone https://github.com/amitb913/silo-mcp.git
cd silo-mcp
go build -o silo-mcp .
```

Move the binary somewhere on your PATH:

```bash
sudo mv silo-mcp /usr/local/bin/
```

### Build the Docker image (optional)

The server will auto-build the default image on first use. To pre-build it:

```bash
docker build -t silo-mcp-env:latest .
```

---

## Setup Guide

### Option 1: MCP Server (works with any MCP client)

Register silo-mcp as an MCP server. Your agent will see the tools and you can ask it to use them.

#### Claude Code

Add to your project's `.mcp.json` or global `~/.claude/settings.json`:

```json
{
  "mcpServers": {
    "silo-mcp": {
      "command": "silo-mcp"
    }
  }
}
```

To use a specific profile or remote host:

```json
{
  "mcpServers": {
    "silo-mcp": {
      "command": "silo-mcp",
      "args": ["-profile", "remote-dev"]
    }
  }
}
```

Then ask Claude Code:

```
Use delegate_task to fix the failing tests in ./src/auth/
```

#### opencode

Add to your `opencode.json` (project-level or `~/.config/opencode/opencode.json`):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "silo-mcp": {
      "type": "local",
      "command": ["silo-mcp"],
      "enabled": true
    }
  }
}
```

Then ask opencode:

```
Use the delegate_task tool to refactor the auth module to use JWT
```

## How It Works

### The `delegate_task` flow

When you (or your AI agent) call `delegate_task`:

```
delegate_task(task="Fix the auth bug in login.go", files="./src,./go.mod")
```

1. **Container ready** -- ensures the Docker container is running (builds image / starts container if needed)
2. **Auth injection** -- copies `~/.claude/` (or `~/.opencode/`, depending on agent) and cache directories into the container at `/root/`. Forwards API key env vars
3. **File sync** -- copies your specified files into `/workspace/` inside the container, excluding `.git`, `node_modules`, etc. Creates a git commit (`initial sync`) to enable diffing later
4. **Agent launch** -- runs the remote AI agent (e.g., `claude -p --output-format json --max-turns 50 --permission-mode auto "Your task..."`) inside the container
5. **Collect results** -- after the agent finishes, runs `git diff` to capture all changes
6. **Return** -- sends back a JSON result with the diff, summary, list of changed/created/deleted files, agent log, and exit code

Your local agent then reviews the diff and applies it to your local codebase.

### Permissions Inside the Container

The remote AI agent runs inside an isolated Docker container, so silo-mcp automatically configures permissions so the agent can work autonomously without interactive prompts:

**Claude Code:** Launched with `--permission-mode auto`, which auto-approves all tool usage (bash, file writes, edits, etc.). Note: `--dangerously-skip-permissions` and `--permission-mode bypassPermissions` are blocked when running as root inside the container; `auto` is the correct mode for sandboxed use.

**opencode:** Before launching, silo-mcp patches the `opencode.json` config to set `"permission": "allow"`, which permits all tools without prompts (per [opencode's permission docs](https://opencode.ai/docs/permissions/)). The original config is backed up and restored after the run.

Both approaches are safe because the agent runs inside a disposable container with no access to your host filesystem.

### Authentication

The server copies auth credentials **one-way into** the container (never back). Priority order:

| Priority | Method | Details |
|----------|--------|---------|
| 1 | Auth directories | `~/.claude/`, `~/.opencode/`, `~/.config/opencode/` copied to `/root/...` in container |
| 2 | Cache directories | `~/.cache/claude/`, `~/.cache/opencode/` copied in for session continuity |
| 3 | API key env vars | `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` forwarded to container environment |
| 4 | Fail with message | If none of the above are available, returns an error telling you to log in or set a key |

At least one auth method must be available. If you use SSO/OAuth (e.g., `claude login`), just make sure you're logged in locally before using silo-mcp.

## Tools Reference

### High-Level

| Tool | Description |
|------|-------------|
| `delegate_task` | One-shot: syncs files, launches remote AI agent, returns diff + summary |

**Parameters:**

| Param | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `task` | string | yes | -- | Task description for the remote agent |
| `files` | string | no | current directory | Comma-separated file/directory paths to sync |
| `agent` | string | no | from config | `"claude"` or `"opencode"` |
| `exclude_patterns` | string | no | -- | Additional comma-separated glob exclusions |
| `timeout` | number | no | 600 | Max seconds for remote agent |

**Returns** (JSON):

```json
{
  "summary": "Agent's description of changes",
  "diff": "unified diff of all changes",
  "files_changed": ["src/auth/login.go"],
  "files_created": ["src/auth/login_test.go"],
  "files_deleted": [],
  "exit_code": 0,
  "agent_log": "full agent output (truncated to 100KB)",
  "duration": "2m34s",
  "agent": "claude"
}
```

### Low-Level Tools

#### Shell & Execution

| Tool | Parameters | Description |
|------|-----------|-------------|
| `shell_exec` | `command` (required), `workdir` | Run any shell command as root |

#### File Operations

| Tool | Parameters | Description |
|------|-----------|-------------|
| `file_read` | `path` (required), `offset`, `limit` | Read file contents |
| `file_write` | `path` (required), `content` (required) | Write/overwrite a file |
| `file_list` | `path` (required), `flags` | List directory contents |

#### Search

| Tool | Parameters | Description |
|------|-----------|-------------|
| `file_search_glob` | `pattern` (required), `path`, `max_results` | Find files by glob pattern |
| `file_search_grep` | `pattern` (required), `path`, `include`, `max_results` | Search file contents by regex |

#### Package Management

| Tool | Parameters | Description |
|------|-----------|-------------|
| `package_install` | `packages` (required), `manager` | Install via apt/pip/npm/go |

#### Process Management

| Tool | Parameters | Description |
|------|-----------|-------------|
| `process_list` | `filter` | List running processes |
| `process_kill` | `target` (required), `signal` | Kill by PID or name |

#### Network

| Tool | Parameters | Description |
|------|-----------|-------------|
| `network_request` | `url` (required), `method`, `body`, `headers` | HTTP request from container |
| `port_check` | `port` (required), `host` | Check if a port is open |

#### Container Management

| Tool | Parameters | Description |
|------|-----------|-------------|
| `container_status` | -- | Container health + resource usage |
| `container_restart` | -- | Restart the container |
| `container_stop` | -- | Stop the container |

#### File Sync

| Tool | Parameters | Description |
|------|-----------|-------------|
| `sync_files_to_remote` | `paths` (required), `exclude_patterns` | Copy files into container |
| `sync_files_from_remote` | `remote_path` (required), `local_path` (required) | Copy files from container |
| `get_diff` | -- | Git diff of container changes since last sync |

#### Agent Management

| Tool | Parameters | Description |
|------|-----------|-------------|
| `start_remote_agent` | `task` (required), `agent`, `timeout`, `workdir` | Launch AI agent in container |
| `inject_auth` | `agent` | Copy auth credentials into container |

## Configuration

silo-mcp uses a layered configuration system: **config file** -> **environment variables** -> **CLI flags** (highest priority).

### Config file

Searched in order (first found wins):

1. Path from `-config` flag or `SILO_MCP_CONFIG` env var
2. `~/.config/silo-mcp/config.json`
3. `~/.silo-mcp.json`
4. `./silo-mcp.json`

Copy `config.example.json` to get started:

```bash
mkdir -p ~/.config/silo-mcp
cp config.example.json ~/.config/silo-mcp/config.json
```

### Full config example

```json
{
  "default_profile": "local",
  "default_agent": "claude",
  "profiles": {
    "local": {
      "mode": "docker",
      "image": "silo-mcp-env:latest",
      "dockerfile": "",
      "container_name": "silo-mcp-default",
      "mounts": [],
      "env": {}
    },
    "remote-dev": {
      "mode": "ssh",
      "host": "dev.example.com",
      "user": "root",
      "port": 22,
      "key_path": "~/.ssh/id_ed25519",
      "docker_image": "silo-mcp-env:latest",
      "container_name": "silo-mcp-remote",
      "env": {}
    }
  },
  "agents": {
    "claude": {
      "command": "claude",
      "args": ["-p", "--output-format", "json", "--max-turns", "50", "--permission-mode", "auto"],
      "auth_dirs": ["~/.claude"],
      "cache_dirs": ["~/.cache/claude"],
      "env_keys": ["ANTHROPIC_API_KEY"]
    },
    "opencode": {
      "command": "opencode",
      "args": [],
      "auth_dirs": ["~/.opencode", "~/.config/opencode"],
      "cache_dirs": ["~/.cache/opencode"],
      "env_keys": ["OPENAI_API_KEY", "ANTHROPIC_API_KEY"]
    }
  },
  "sync": {
    "default_excludes": [
      ".git", "node_modules", "__pycache__", ".venv",
      "vendor", ".DS_Store", ".idea", ".vscode"
    ]
  }
}
```

> **Note:** The `--permission-mode auto` flag in Claude's args ensures the remote agent can use all tools without interactive prompts. For opencode, permissions are handled automatically via config patching (see [Permissions Inside the Container](#permissions-inside-the-container)). If you override `args`, silo-mcp will append `--permission-mode auto` for Claude automatically if you don't include it.

### CLI flags

```
silo-mcp [flags]

  -profile string       Config profile to use (default: "local")
  -agent string         AI agent: "claude" or "opencode" (default: "claude")
  -host string          Remote SSH host (overrides profile)
  -user string          Remote SSH user (overrides profile)
  -key string           SSH key path (overrides profile)
  -image string         Docker image (overrides profile)
  -dockerfile string    Path to custom Dockerfile
  -config string        Config file path
```

### Environment variables

| Variable | Overrides |
|----------|-----------|
| `SILO_MCP_PROFILE` | `-profile` |
| `SILO_MCP_AGENT` | `-agent` |
| `SILO_MCP_HOST` | `-host` |
| `SILO_MCP_USER` | `-user` |
| `SILO_MCP_IMAGE` | `-image` |
| `SILO_MCP_KEY` | `-key` |
| `SILO_MCP_CONFIG` | `-config` |

### Profiles

#### Local Docker (default)

```json
{
  "mode": "docker",
  "image": "silo-mcp-env:latest",
  "container_name": "silo-mcp-default"
}
```

Uses `docker exec` locally. The simplest setup -- just needs Docker running.

#### Remote SSH [Under dev]

```json
{
  "mode": "ssh",
  "host": "dev.example.com",
  "user": "root",
  "port": 22,
  "key_path": "~/.ssh/id_ed25519",
  "docker_image": "silo-mcp-env:latest",
  "container_name": "silo-mcp-remote"
}
```

SSHes into the remote host and runs `docker exec` there. Requires:
- SSH key-based authentication
- Docker installed and running on the remote host
- The `silo-mcp-env:latest` image available on the remote host

Quick ad-hoc remote connection without config file:

```bash
silo-mcp -host dev.example.com -user root -key ~/.ssh/id_ed25519
```

## Custom Dockerfile

To use a custom container image:

1. Write your Dockerfile:

```dockerfile
FROM ubuntu:24.04
RUN apt-get update && apt-get install -y python3 python3-pip
RUN npm install -g @anthropic-ai/claude-code
WORKDIR /workspace
CMD ["sleep", "infinity"]
```

2. Either reference it in your config:

```json
{
  "profiles": {
    "python-env": {
      "mode": "docker",
      "dockerfile": "./my-custom/Dockerfile",
      "container_name": "silo-mcp-python"
    }
  }
}
```

Or pass it as a flag:

```bash
silo-mcp -dockerfile ./my-custom/Dockerfile
```

The server will build the image automatically if the configured image doesn't exist.

## Default Container Image

The bundled Dockerfile creates an Ubuntu 24.04 image with:

- **Build tools**: build-essential, git, curl, wget
- **Languages**: Python 3, Node.js + npm, Go 1.23
- **AI agents**: Claude Code (`@anthropic-ai/claude-code`), opencode
- **Search tools**: ripgrep, fd-find
- **Utilities**: vim, nano, jq, htop, tree, net-tools, iproute2, dnsutils

## File Sync

When syncing files to the container, these patterns are excluded by default:

```
.git  node_modules  __pycache__  .venv  vendor  .DS_Store  .idea  .vscode
```

Add more via the `exclude_patterns` parameter on `delegate_task` or `sync_files_to_remote`, or configure them globally in the `sync.default_excludes` config field.

## Examples

### Delegate a complex task

Ask your AI agent:

> "Use delegate_task to refactor the authentication module in ./src/auth/ to use JWT tokens instead of session cookies. Make sure all tests pass."

### With Claude Code sub-agent (automatic)

If you set up the sub-agent (Option 2 above), just describe what you want. Claude will automatically delegate to the sandbox:

> "Install Redis, add a caching layer to the API, and make sure all tests pass."

Claude recognizes this needs package installation and isolated testing, delegates to silo-sandbox, and returns the diff for you to review.

### Manual step-by-step (low-level tools)

For more control, your agent can use the individual tools:

```
1. sync_files_to_remote(paths="./src,./package.json,./tsconfig.json")
2. inject_auth(agent="claude")
3. shell_exec(command="npm install")
4. start_remote_agent(task="Fix the type errors in src/api/handlers.ts")
5. get_diff()
6. sync_files_from_remote(remote_path="/workspace/src", local_path="./src")
```

### Run tests in isolation

> "Use shell_exec to run `go test ./...` in the container and show me the results"

### Install dependencies and explore

> "Use package_install to install postgresql-client, then use shell_exec to test the database connection"

## Architecture

```
silo-mcp/
|-- main.go                    # Entry point, MCP server bootstrap (stdio)
|-- config/
|   '-- config.go              # Layered config: file -> env -> CLI flags
|-- container/
|   |-- manager.go             # Container lifecycle (lazy init)
|   |-- docker.go              # Local Docker backend (docker CLI)
|   |-- ssh.go                 # Remote SSH backend
|   '-- auth.go                # Auth credential injection
|-- sync/
|   '-- sync.go                # File sync + git-based diffing
|-- agent/
|   |-- agent.go               # Runner interface + factory
|   |-- claude.go              # Claude Code launcher + output parser
|   '-- opencode.go            # opencode launcher + permission config + output parser
|-- tools/
|   |-- tools.go               # Tool registration
|   |-- delegate.go            # delegate_task (high-level)
|   |-- shell.go               # shell_exec
|   |-- files.go               # file_read, file_write, file_list
|   |-- search.go              # file_search_glob, file_search_grep
|   |-- packages.go            # package_install
|   |-- process.go             # process_list, process_kill
|   |-- network.go             # network_request, port_check
|   |-- container_mgmt.go      # container_status, container_restart, container_stop
|   |-- sync_tools.go          # sync_files_to_remote, sync_files_from_remote, get_diff
|   '-- agent_tools.go         # start_remote_agent, inject_auth
|-- results/
|   '-- diff.go                # Diff formatting utilities
'-- Dockerfile                 # Default container image
```

## License

MIT



# Warning

Everything is provided without warranty! **It was written almost completely using Claude Opus** (I have very limited experience in Go, and that is not going to change anytime soon). So please be cautious. 
