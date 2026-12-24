package gui

import (
	_ "embed"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/samzong/prompts/internal/api"
	"github.com/samzong/prompts/internal/gui/assets"
	"github.com/samzong/prompts/internal/store"
)

//go:embed appicon.png
var appIcon []byte

type host struct {
	app      *application.App
	store    *store.Store
	mu       sync.Mutex
	pasteMu  sync.Mutex
	clip     clipboardGuard
	mainWin  *application.WebviewWindow
	picker   *application.WebviewWindow
	shortcut string
	started  atomic.Bool
}

func Run(st *store.Store, version string) error {
	h := &host{store: st}
	handler := api.New(st, h, assets.FS, version)
	h.app = application.New(application.Options{
		Name:        "Prompts",
		Description: "System-level prompt launcher",
		Icon:        appIcon,
		Assets:      application.AssetOptions{Handler: handler},
		Mac: application.MacOptions{
			ActivationPolicy:                                application.ActivationPolicyRegular,
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.samzong.prompts",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				h.showMain()
			},
		},
		OnShutdown: func() {
			_ = st.Close()
		},
	})

	h.setupTray()
	st.OnChange(h.notifyChanged)

	cfg := st.Settings()
	if cfg.ShortcutEnabled && cfg.Shortcut != "" {
		_ = h.ApplyShortcut(cfg.Shortcut, true)
	}

	h.openMain()
	h.app.Event.RegisterApplicationEventHook(events.Mac.ApplicationShouldHandleReopen, func(e *application.ApplicationEvent) {
		e.Cancel()
		h.showMain()
	})
	h.app.Event.OnApplicationEvent(events.Mac.ApplicationDidChangeScreenParameters, func(*application.ApplicationEvent) {
		application.InvokeAsync(func() {
			h.mu.Lock()
			p := h.picker
			h.mu.Unlock()
			if p != nil && p.IsVisible() {
				repositionPicker(p)
			}
		})
	})
	h.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		h.started.Store(true)
		time.AfterFunc(600*time.Millisecond, func() {
			application.InvokeAsync(func() {
				h.ensurePicker()
			})
		})
	})

	return h.app.Run()
}

func (h *host) openMain() {
	if h.started.Load() {
		prepareMainWindow()
	}
	h.mu.Lock()
	w := h.mainWin
	if w == nil {
		opts := application.WebviewWindowOptions{
			Name:            "main",
			Title:           "Prompts",
			URL:             "/",
			Width:           1120,
			Height:          740,
			MinWidth:        760,
			MinHeight:       520,
			InitialPosition: application.WindowCentered,
			Mac: application.MacWindow{
				TitleBar: application.MacTitleBarHiddenInset,
			},
		}
		if bg, ok := themeBG(h.store.Settings().Theme); ok {
			opts.BackgroundColour = bg
		}
		w = h.app.Window.NewWithOptions(opts)
		w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
			h.mu.Lock()
			wasMain := h.mainWin == w
			if wasMain {
				h.mainWin = nil
			}
			h.mu.Unlock()
			if wasMain {
				hideDockOnMainClose(w)
			}
		})
		h.mainWin = w
	}
	h.mu.Unlock()
	w.Show()
	w.Focus()
	if h.started.Load() {
		focusMainWindow(w)
	}
}

func (h *host) showMain() {
	if !h.started.Load() {
		return
	}
	application.InvokeAsync(h.openMain)
}

func (h *host) ensurePicker() *application.WebviewWindow {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.picker != nil {
		return h.picker
	}
	opts := application.WebviewWindowOptions{
		Name:            "picker",
		Title:           "Quick Picker",
		URL:             "/picker.html",
		Width:           pickerDefaultWidth,
		Height:          pickerDefaultHeight,
		MinWidth:        pickerMinWidth,
		MinHeight:       pickerMinHeight,
		Frameless:       true,
		AlwaysOnTop:     true,
		Hidden:          true,
		HideOnFocusLost: false,
		HideOnEscape:    false,
		InitialPosition: application.WindowCentered,
		Mac: application.MacWindow{
			CornerRadius: 12,
			WindowClass:  application.MacWindowClassPanel,
			WindowLevel:  application.MacWindowLevelPopUpMenu,
			PanelPreferences: application.MacPanelPreferences{
				FloatingPanel: true,
				NonActivating: true,
			},
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary |
				application.MacWindowCollectionBehaviorTransient |
				application.MacWindowCollectionBehaviorIgnoresCycle,
		},
	}
	if bg, ok := themeBG(h.store.Settings().Theme); ok {
		opts.BackgroundColour = bg
	}
	w := h.app.Window.NewWithOptions(opts)
	configurePicker(w)
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		clearFrontApp()
		w.Hide()
		w.ExecJS("window.promptsPickerReset && window.promptsPickerReset()")
	})
	w.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) {
		clearFrontApp()
		w.Hide()
		w.ExecJS("window.promptsPickerReset && window.promptsPickerReset()")
	})
	h.picker = w
	return w
}

func hideAndRestorePicker(p *application.WebviewWindow) bool {
	target := takeFrontApp()
	if p != nil {
		p.Hide()
		p.ExecJS("window.promptsPickerReset && window.promptsPickerReset()")
	}
	return activateApp(target)
}

func (h *host) togglePicker() {
	if !h.started.Load() {
		return
	}
	application.InvokeAsync(func() {
		w := h.ensurePicker()
		if w.IsVisible() {
			hideAndRestorePicker(w)
			return
		}
		rememberFrontApp()
		presentPicker(w)
		w.ExecJS("window.promptsPickerWake && window.promptsPickerWake()")
	})
}

func (h *host) notifyChanged() {
	if !h.started.Load() {
		return
	}
	application.InvokeAsync(func() {
		h.mu.Lock()
		m, p := h.mainWin, h.picker
		h.mu.Unlock()
		if m != nil {
			m.ExecJS("window.promptsReload && window.promptsReload()")
		}
		if p != nil {
			p.ExecJS("window.promptsReload && window.promptsReload()")
		}
	})
}

func (h *host) ReadClipboard() string {
	text, _ := h.app.Clipboard.Text()
	return text
}

func (h *host) Copy(text string) error {
	h.pasteMu.Lock()
	defer h.pasteMu.Unlock()
	h.clip.invalidate()
	if !h.app.Clipboard.SetText(text) {
		return errors.New("clipboard copy failed")
	}
	return nil
}

func (h *host) Paste(text string) (bool, bool, error) {
	h.pasteMu.Lock()
	defer h.pasteMu.Unlock()
	prevClip, hadPrev := h.app.Clipboard.Text()
	seq := h.clip.begin(prevClip, hadPrev, text)
	if !h.app.Clipboard.SetText(text) {
		h.clip.cancel(seq)
		return false, false, errors.New("clipboard copy failed")
	}
	canPaste := runtime.GOOS == "darwin" && axTrusted(false)
	needsAX := runtime.GOOS == "darwin" && !canPaste
	if !h.started.Load() {
		h.clip.cancel(seq)
		return false, needsAX, nil
	}
	restoredCh := make(chan bool, 1)
	application.InvokeAsync(func() {
		h.mu.Lock()
		p := h.picker
		h.mu.Unlock()
		restoredCh <- hideAndRestorePicker(p)
	})
	restored := <-restoredCh
	if !canPaste || !restored {
		h.clip.cancel(seq)
		return false, needsAX, nil
	}
	go func() {
		time.Sleep(120 * time.Millisecond)
		if !h.clip.isCurrent(seq) {
			return
		}
		sendCmdV()
		time.Sleep(450 * time.Millisecond)
		h.pasteMu.Lock()
		cur, ok := h.app.Clipboard.Text()
		if saved, restore := h.clip.takeRestore(seq, cur, ok, text); restore {
			h.app.Clipboard.SetText(saved)
		}
		h.pasteMu.Unlock()
	}()
	return true, false, nil
}

func (h *host) HidePicker() {
	if !h.started.Load() {
		return
	}
	application.InvokeAsync(func() {
		h.mu.Lock()
		p := h.picker
		h.mu.Unlock()
		hideAndRestorePicker(p)
	})
}

func (h *host) AccessibilityTrusted() bool {
	return axTrusted(false)
}

func (h *host) PromptAccessibility() bool {
	return axTrusted(true)
}

func (h *host) PickSourceDir() (string, error) {
	if !h.started.Load() {
		return "", errors.New("app not ready")
	}
	dialog := h.app.Dialog.OpenFile().
		SetTitle("Add Prompt Folder").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		ShowHiddenFiles(true)
	h.mu.Lock()
	m := h.mainWin
	h.mu.Unlock()
	if m != nil {
		dialog.AttachToWindow(m)
	}
	return dialog.PromptForSingleSelection()
}

func (h *host) OpenDataDir(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return errors.New("path is not a directory")
	}
	switch runtime.GOOS {
	case "darwin":
		ext := strings.ToLower(filepath.Ext(dir))
		switch ext {
		case ".app", ".bundle", ".pkg", ".framework", ".plugin", ".prefpane", ".kext":
			return errors.New("refusing to open bundle")
		}
		return exec.Command("open", "-a", "Finder", "--", dir).Start()
	case "windows":
		return exec.Command("explorer", dir).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}

func (h *host) ApplyShortcut(shortcut string, enabled bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	prev := h.shortcut
	if prev != "" {
		_ = h.app.GlobalShortcut.Unregister(prev)
		h.shortcut = ""
	}
	if !enabled || shortcut == "" {
		return nil
	}
	if err := h.app.GlobalShortcut.Register(shortcut, h.togglePicker); err != nil {
		if prev != "" && h.app.GlobalShortcut.Register(prev, h.togglePicker) == nil {
			h.shortcut = prev
		}
		return err
	}
	h.shortcut = shortcut
	return nil
}

func (h *host) ApplyTheme(theme store.Theme) {
	if !h.started.Load() {
		return
	}
	bg, ok := themeBG(theme)
	if !ok {
		return
	}
	application.InvokeAsync(func() {
		h.mu.Lock()
		m, p := h.mainWin, h.picker
		h.mu.Unlock()
		if m != nil {
			m.SetBackgroundColour(bg)
		}
		if p != nil {
			p.SetBackgroundColour(bg)
		}
	})
}

func themeBG(theme store.Theme) (application.RGBA, bool) {
	switch theme {
	case store.ThemeDark:
		return application.NewRGB(23, 23, 27), true
	case store.ThemeLight:
		return application.NewRGB(244, 244, 246), true
	default:
		return application.RGBA{}, false
	}
}
