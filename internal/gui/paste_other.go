//go:build !darwin

package gui

import (
	_ "embed"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed tray.png
var trayIcon []byte

func (h *host) setupTray() {
	tray := h.app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("Prompts")

	menu := h.app.NewMenu()
	menu.Add("Quick Picker").OnClick(func(*application.Context) { h.togglePicker() })
	menu.Add("Open Prompts").OnClick(func(*application.Context) { h.showMain() })
	menu.Add("Open Config Folder").OnClick(func(*application.Context) { _ = h.OpenDataDir(h.store.Dir()) })
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { h.app.Quit() })

	tray.SetMenu(menu)
	tray.OnClick(func() { h.togglePicker() })
}

func axTrusted(bool) bool                       { return false }
func rememberFrontApp()                         {}
func clearFrontApp()                            {}
func takeFrontApp() int32                         { return 0 }
func activateApp(int32) bool                      { return false }
func sendCmdV()                                 {}
func configurePicker(*application.WebviewWindow)     {}
func prepareMainWindow()                             {}
func focusMainWindow(*application.WebviewWindow)     {}
func hideDockOnMainClose(*application.WebviewWindow) {}
func repositionPicker(w *application.WebviewWindow) {
	if w != nil {
		w.Center()
	}
}

func presentPicker(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	w.Center()
	w.Show()
	w.Focus()
}
