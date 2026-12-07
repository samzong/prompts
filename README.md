# Prompts

Prompts is a local prompt manager for macOS and Windows. It runs as a desktop application, a local web server, and a command-line tool from one Go binary.

## Architecture

Prompts uses Go, Wails v3, and plain HTML, CSS, and JavaScript with no frontend bundler.

- `internal/store`: holds all prompts, folders, tags, and configuration in memory, builds a lowercase search index, writes `data.json` atomically, and migrates legacy `prompts-data/*.json` files without deleting them.
- `internal/api`: serves the JSON API and the embedded web assets through one `http.Handler`.
- `internal/gui`: runs the global shortcut, Quick Picker overlay, main window, and (on non-macOS) system tray. Closing the main window destroys its webview so background memory stays low.
- `internal/autostart`: configures login startup on macOS and Windows.

## Features

- Main window: create, edit, filter, and delete prompts, folders, and tags.
- Variable templates: detect `{variable}` placeholders automatically, fill values in the detail view, and copy raw or substituted text.
- Quick Picker: press the global shortcut (`CmdOrCtrl+Shift+P` by default) to search and copy or paste a prompt with keyboard navigation.
- Local web mode: run `prompts web` to open the same interface in a browser on `127.0.0.1:17321`.
- CLI mode: run `prompts ls`, `prompts search`, `prompts copy`, `prompts add`, and `prompts path` from a terminal.
- Settings: switch Light, Dark, or System themes immediately, record a global shortcut, toggle login startup, open the data directory, and look up the latest GitHub release.

## Commands

Run these commands from the repository root.

```bash
make dev     # Run the desktop app in development mode
make build   # Build dist/prompts for the current platform
make app     # Build dist/Prompts.app on macOS
make install # Build, sign, replace /Applications/Prompts.app, and relaunch on macOS
make cli     # Build dist/prompts-cli with CGO_ENABLED=0 and -tags nogui
make test    # Run go vet and go test with -race for GUI and nogui builds
make bench   # Run store search and usage benchmarks
```

Use the CLI subcommands with a built binary.

```bash
prompts                                   # Launch the desktop app
prompts web --addr 127.0.0.1:17321        # Serve the web UI locally
prompts ls --tag dev                      # List prompts with a tag
prompts search "code review"              # Search prompts by rank
prompts copy "Code Review" --var lang=Go  # Substitute variables and copy
prompts add --title "T" --content "C"     # Add a prompt from the terminal
prompts path                              # Print the data directory path
```

## Data Storage

Prompts stores all data in one human-readable `data.json` file inside the platform application directory (`~/Library/Application Support/com.samzong.prompts` on macOS, `%APPDATA%\com.samzong.prompts` on Windows). Set `PROMPTS_DATA_DIR` to override this location. On first launch, Prompts imports existing legacy `prompts-data/*.json` and `prompts/settings.json` files without modifying them.
