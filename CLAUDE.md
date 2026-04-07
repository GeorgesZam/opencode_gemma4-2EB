# CLAUDE.md

## Project

opencode-gemma4 — single Go binary that bootstraps Node.js + Ollama + opencode-ai on first run, then launches OpenCode pointed at a local `gemma4:e4` model via Ollama.

## Build & Run

```bash
go build -o opencode-gemma4 .   # build locally
go vet ./...                     # lint
./opencode-gemma4                # run (downloads deps on first launch)
./opencode-gemma4 --launcher-version
```

## Architecture

Single file `main.go`. On first run:
1. Downloads Node.js v22.15.0 to `~/.opencode-gemma4/node/`
2. Downloads Ollama v0.6.5 to `~/.opencode-gemma4/ollama/`
3. `npm install opencode-ai` into `~/.opencode-gemma4/opencode/`

Each run:
1. Checks `http://localhost:11434` — starts `ollama serve` in background if needed
2. `ollama pull gemma4:e4`
3. `opencode --model ollama/gemma4:e4`

## Release

Push a `v*` tag to trigger GitHub Actions, which cross-compiles for:
- `windows/amd64` → `opencode-gemma4.exe`
- `darwin/arm64` → `opencode-gemma4-darwin-arm64`
- `darwin/amd64` → `opencode-gemma4-darwin-amd64`
- `linux/amd64` → `opencode-gemma4-linux-amd64`

All binaries are attached to the GitHub Release automatically.
