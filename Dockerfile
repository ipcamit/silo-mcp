FROM ubuntu:24.04

ENV DEBIAN_FRONTEND=noninteractive

# System tools
RUN apt-get update && apt-get install -y \
    build-essential git curl wget vim nano unzip \
    python3 python3-pip python3-venv \
    nodejs npm \
    net-tools iproute2 dnsutils \
    htop tree jq ripgrep fd-find \
    ca-certificates gnupg \
    && rm -rf /var/lib/apt/lists/*

# Go
RUN curl -fsSL https://go.dev/dl/go1.23.6.linux-amd64.tar.gz \
    | tar -C /usr/local -xz
ENV PATH="/usr/local/go/bin:/root/go/bin:${PATH}"

# Claude Code (npm global)
RUN npm install -g @anthropic-ai/claude-code

# opencode (Go install)
RUN go install github.com/opencode-ai/opencode@latest

# Git config so agents can make commits
RUN git config --global user.name "silo-mcp" && \
    git config --global user.email "silo-mcp@local" && \
    git config --global init.defaultBranch main

WORKDIR /workspace

CMD ["sleep", "infinity"]
