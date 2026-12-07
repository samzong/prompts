# CLAUDE.md

This file describes the layout, commands, and release rules for this repository.

## Project Overview

Prompts is a local prompt manager built with Go, Wails v3, and plain embedded HTML, CSS, and JavaScript. One Go binary provides the desktop application, local web server (`prompts web`), and CLI subcommands (`ls`, `search`, `copy`, `add`, `path`).

## Development Commands

Run these commands from the repository root:

```bash
make test    # Run go vet and go test -race for both default and nogui tags
make bench   # Run internal/store search and copy benchmarks
make build   # Build dist/prompts (uses build/darwin/footprint-overlay.sh on macOS)
make app     # Assemble dist/Prompts.app on macOS
make install # Build, sign, replace /Applications/Prompts.app, and launch on macOS
make cli     # Build CGO_ENABLED=0 headless dist/prompts-cli (-tags nogui)
make dev     # Run the desktop application directly with go run .
```

## Architecture

- `main.go`: parses CLI subcommands (`web`, `ls`, `search`, `copy`, `add`, `path`, `version`) and launches the desktop application when no subcommand is given.
- `internal/store/store.go`: single source of truth for prompts, folders, tags, and configuration. It maintains an in-memory search index, writes `data.json` atomically, debounces usage count writes by 2 seconds, and migrates legacy `prompts-data/*.json` files on first run.
- `internal/api/handler.go`: serves `/api/*` JSON endpoints and embedded static assets through one `http.Handler`, enforces same-origin checks on mutating API calls, and checks the latest GitHub release.
- `internal/gui/app.go`: Wails v3 desktop host (`!nogui` build tag). It manages the global shortcut, single-instance handoff, pre-warmed Quick Picker panel, non-macOS system tray, and lightweight main window destruction on close.
- `internal/gui/assets/`: static `index.html`, `picker.html`, `app.css`, `app.js`, and `picker.js` embedded with `//go:embed`. No frontend build step or npm package is used.
- `internal/autostart/`: writes the macOS LaunchAgent plist or Windows Registry Run entry.

## Release Process

1. Keep `VERSION` and `var version = "..."` in `main.go` equal at all times.
2. Run `./scripts/release.sh <version>` with `git-cliff` 2.14.1 installed to update `VERSION`, `main.go`, and `CHANGELOG.md`, run `make test`, commit with sign-off, and tag `v<version>`.
3. Release CI validates the tag with `scripts/check-release-tag.py`, runs `make test`, `make app`, and `make cli`, builds macOS, Windows, and Linux CLI artifacts, and publishes checksums.
4. Homebrew updates run in `samzong/homebrew-tap`.
