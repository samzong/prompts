# Prompts

Prompts is a local desktop prompt launcher and manager for macOS and Windows. It mounts local Markdown directories (such as `~/.agents/commands`) and injects prompts into any app via a global Quick Picker.

## Architecture

Prompts uses Go, Wails v3, and plain HTML, CSS, and JavaScript with no frontend bundler.

- `internal/store`: mounts local Markdown folders from `config.json`, tracks usage counts separately in `usage.json`, maintains an in-memory search index, and writes Markdown files atomically.
- `internal/api`: serves the JSON API and embedded web assets through one `http.Handler` for the desktop webviews.
- `internal/gui`: runs the global shortcut, Quick Picker overlay (with macOS fullscreen support, active-screen positioning, and Auto-Paste), main window, and (on non-macOS) system tray. Closing the main window destroys its webview so background memory stays low.
- `internal/autostart`: configures login startup on macOS and Windows.

## Features

- Mounted Markdown folders: read and edit `*.md` files live without polluting Git repositories with usage metadata.
- Quick Picker: press the global shortcut (`CmdOrCtrl+Shift+P` by default) to search, fill `{variable}` placeholders inline, inject `{clipboard}`/`{date}`, and paste or copy with keyboard navigation.
- Main window: browse, filter, create, edit, and delete prompts, mount or unmount folders, and configure appearance, shortcuts, Auto-Paste, and login startup.

## Commands

Run these commands from the repository root.

```bash
make dev     # Run the desktop app in development mode
make build   # Build dist/prompts for the current platform
make app     # Build dist/Prompts.app on macOS
make install # Build, sign, replace /Applications/Prompts.app, and relaunch on macOS
make test    # Run go vet and go test with -race
make bench   # Run store search benchmarks
```

## Data Storage

Prompts stores `config.json` and `usage.json` inside the platform application directory (`~/Library/Application Support/com.samzong.prompts` on macOS, `%APPDATA%\com.samzong.prompts` on Windows). Set `PROMPTS_DATA_DIR` to override this location. Prompt files live as plain Markdown in your mounted folders (auto-detecting `~/.agents/commands` on first launch, or defaulting to a local `prompts/` folder).
