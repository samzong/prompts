# CLAUDE.md

This file describes the layout, commands, and release rules for this repository.

## Project Overview

Prompts is a local desktop prompt launcher and manager for macOS and Windows built with Go, Wails v3, and plain embedded HTML, CSS, and JavaScript.

## Development Commands

Run these commands from the repository root:

```bash
make test    # Run go vet and go test -race
make bench   # Run internal/store search benchmarks
make build   # Build dist/prompts (uses build/darwin/footprint-overlay.sh on macOS)
make app     # Assemble dist/Prompts.app on macOS
make install # Build, sign, replace /Applications/Prompts.app, and launch on macOS
make dev     # Run the desktop application directly with go run .
```

## Architecture

- `main.go`: opens the local store and launches the desktop application (or prints the version with `version` / `--version` / `-v`).
- `internal/store/`: mounts local Markdown folders (`config.json`), tracks usage separately (`usage.json`), maintains an in-memory search index, renders `{variable}`/`{clipboard}`/`{date}` templates, and writes Markdown files atomically.
- `internal/api/handler.go`: serves `/api/*` JSON endpoints and embedded static assets through one `http.Handler` for the desktop webviews.
- `internal/gui/`: Wails v3 desktop host managing the global shortcut, single-instance handoff, pre-warmed Quick Picker panel (macOS fullscreen overlay, active-screen centering, Auto-Paste), non-macOS system tray, and lightweight main window destruction on close.
- `internal/gui/assets/`: static `index.html`, `picker.html`, `app.css`, `app.js`, `views.js`, `dom.js`, `icons.js`, and `picker.js` embedded with `//go:embed`. No frontend build step or npm package is used.
- `internal/autostart/`: writes the macOS LaunchAgent plist or Windows Registry Run entry.

## Release Process

1. Keep `VERSION` and `var version = "..."` in `main.go` equal at all times.
2. Run `./scripts/release.sh <version>` with `git-cliff` 2.14.1 installed to update `VERSION`, `main.go`, and `CHANGELOG.md`, run `make test`, commit with sign-off, and tag `v<version>`.
3. Release CI validates the tag with `scripts/check-release-tag.py`, runs `make test` and `make app`, builds macOS and Windows desktop artifacts, and publishes checksums.
4. Homebrew updates run in `samzong/homebrew-tap`.
