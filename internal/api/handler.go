package api

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/samzong/prompts/internal/autostart"
	"github.com/samzong/prompts/internal/store"
)

type Host interface {
	IsDesktop() bool
	ReadClipboard() string
	Copy(text string) error
	Paste(text string) (pasted bool, needsAccessibility bool, err error)
	HidePicker()
	OpenDataDir(dir string) error
	PickSourceDir() (string, error)
	AccessibilityTrusted() bool
	PromptAccessibility() bool
	ApplyShortcut(shortcut string, enabled bool) error
	ApplyTheme(theme string)
}

type Server struct {
	store      *store.Store
	host       Host
	version    string
	extraHosts map[string]bool
	mux        *http.ServeMux
}

func New(st *store.Store, host Host, assets fs.FS, version string, allowedHosts ...string) http.Handler {
	extra := map[string]bool{}
	for _, h := range allowedHosts {
		if h = strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]")); h != "" {
			extra[h] = true
		}
	}
	s := &Server{store: st, host: host, version: version, extraHosts: extra, mux: http.NewServeMux()}
	s.routes(assets)
	return http.HandlerFunc(s.serve)
}

func (s *Server) isDesktop() bool {
	return s.host != nil && s.host.IsDesktop()
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if !s.isDesktop() && !s.allowedHost(r.Host) {
		writeErr(w, http.StatusForbidden, "host not allowed")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		if site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); site != "" && site != "same-origin" && site != "none" {
			writeErr(w, http.StatusForbidden, "cross-site request blocked")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !s.allowedOrigin(r.Header.Get("Origin"), r.Host) {
				writeErr(w, http.StatusForbidden, "origin not allowed")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes(assets fs.FS) {
	s.mux.HandleFunc("GET /api/state", s.getState)
	s.mux.HandleFunc("GET /api/search", s.search)
	s.mux.HandleFunc("POST /api/reload", s.reload)
	s.mux.HandleFunc("POST /api/prompts", s.createPrompt)
	s.mux.HandleFunc("PUT /api/prompts/{id}", s.updatePrompt)
	s.mux.HandleFunc("DELETE /api/prompts/{id}", s.handleDelete(s.store.DeletePrompt))
	s.mux.HandleFunc("POST /api/prompts/{id}/copy", s.copyPrompt)
	s.mux.HandleFunc("POST /api/sources", s.addSource)
	s.mux.HandleFunc("DELETE /api/sources", s.removeSource)
	s.mux.HandleFunc("POST /api/sources/pick", s.pickSource)
	s.mux.HandleFunc("PUT /api/settings", s.updateSettings)
	s.mux.HandleFunc("POST /api/open-data-dir", s.openDataDir)
	s.mux.HandleFunc("POST /api/accessibility/prompt", s.promptAccessibility)
	s.mux.HandleFunc("POST /api/picker/hide", func(w http.ResponseWriter, _ *http.Request) {
		if s.host != nil {
			s.host.HidePicker()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if assets != nil {
		s.mux.Handle("/", http.FileServerFS(assets))
	}
}

func (s *Server) handleDelete(fn func(string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(r.PathValue("id")); err != nil {
			writeStoreErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) getState(w http.ResponseWriter, _ *http.Request) {
	axTrusted := s.host != nil && s.host.AccessibilityTrusted()
	writeJSON(w, http.StatusOK, struct {
		store.Data
		Version              string `json:"version"`
		DataDir              string `json:"dataDir"`
		Desktop              bool   `json:"desktop"`
		Platform             string `json:"platform"`
		AccessibilityTrusted bool   `json:"accessibilityTrusted"`
	}{
		Data:                 s.store.Snapshot(),
		Version:              s.version,
		DataDir:              s.store.Dir(),
		Desktop:              s.isDesktop(),
		Platform:             runtime.GOOS,
		AccessibilityTrusted: axTrusted,
	})
}

func (s *Server) reload(w http.ResponseWriter, _ *http.Request) {
	s.store.Reload()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	source := q.Get("source")
	if source == "" {
		source = q.Get("folder")
	}
	writeJSON(w, http.StatusOK, s.store.Search(q.Get("q"), source, q.Get("tag"), limit))
}

func (s *Server) createPrompt(w http.ResponseWriter, r *http.Request) {
	var in store.Prompt
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := s.store.CreatePrompt(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) updatePrompt(w http.ResponseWriter, r *http.Request) {
	var in store.Prompt
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := s.store.UpdatePrompt(r.PathValue("id"), in)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) copyPrompt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Variables map[string]string `json:"variables"`
		Paste     bool              `json:"paste"`
		Hide      bool              `json:"hide"`
	}
	if !decodeOptionalJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	vars := req.Variables
	if p, ok := s.store.GetPrompt(id); ok && store.HasDynamicVar(p.Content, "clipboard") {
		if vars == nil {
			vars = map[string]string{}
		}
		if vars["clipboard"] == "" && s.host != nil {
			vars["clipboard"] = s.host.ReadClipboard()
		}
	}
	content, err := s.store.UsePrompt(id, vars)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if req.Paste && s.host != nil && s.store.Settings().AutoPaste {
		pasted, needsAX, err := s.host.Paste(content)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"content":            content,
			"copied":             true,
			"pasted":             pasted,
			"needsAccessibility": needsAX,
		})
		return
	}
	copied := s.host != nil && s.host.Copy(content) == nil
	if (req.Hide || req.Paste) && s.host != nil {
		s.host.HidePicker()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"content":            content,
		"copied":             copied,
		"pasted":             false,
		"needsAccessibility": false,
	})
}

func (s *Server) addSource(w http.ResponseWriter, r *http.Request) {
	if !s.isDesktop() {
		writeErr(w, http.StatusNotImplemented, "manage folders in desktop app or config.json")
		return
	}
	var req struct{ Path string `json:"path"` }
	if !decodeJSON(w, r, &req) {
		return
	}
	src, err := s.store.AddSource(req.Path)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) removeSource(w http.ResponseWriter, r *http.Request) {
	if !s.isDesktop() {
		writeErr(w, http.StatusNotImplemented, "manage folders in desktop app or config.json")
		return
	}
	var req struct{ Path string `json:"path"` }
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.store.RemoveSource(req.Path); err != nil {
		writeStoreErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) pickSource(w http.ResponseWriter, _ *http.Request) {
	if s.host == nil {
		writeErr(w, http.StatusNotImplemented, "unavailable in web mode")
		return
	}
	chosen, err := s.host.PickSourceDir()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(chosen) == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	src, err := s.store.AddSource(chosen)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) promptAccessibility(w http.ResponseWriter, _ *http.Request) {
	if s.host == nil {
		writeErr(w, http.StatusNotImplemented, "unavailable in web mode")
		return
	}
	trusted := s.host.PromptAccessibility()
	writeJSON(w, http.StatusOK, map[string]bool{"trusted": trusted})
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var in store.Settings
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Shortcut = store.NormalizeShortcut(in.Shortcut)
	prev := s.store.Settings()
	shortcutChanged := s.host != nil && (in.Shortcut != prev.Shortcut || in.ShortcutEnabled != prev.ShortcutEnabled)
	if shortcutChanged {
		if err := s.host.ApplyShortcut(in.Shortcut, in.ShortcutEnabled); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if s.isDesktop() && in.StartAtLogin != prev.StartAtLogin {
		if err := autostart.Set(in.StartAtLogin); err != nil {
			if shortcutChanged {
				_ = s.host.ApplyShortcut(prev.Shortcut, prev.ShortcutEnabled)
			}
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	saved, err := s.store.UpdateSettings(in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.host != nil && saved.Theme != prev.Theme {
		s.host.ApplyTheme(saved.Theme)
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) openDataDir(w http.ResponseWriter, r *http.Request) {
	if s.host == nil {
		writeErr(w, http.StatusNotImplemented, "unavailable in web mode")
		return
	}
	var req struct{ Path string `json:"path"` }
	if !decodeOptionalJSON(w, r, &req) {
		return
	}
	target := s.store.Dir()
	if req.Path != "" {
		allowed := false
		for _, src := range s.store.Settings().Sources {
			if src == req.Path {
				allowed = true
				target = src
				break
			}
		}
		if !allowed {
			writeErr(w, http.StatusBadRequest, "path is not a mounted source")
			return
		}
	}
	if fi, err := os.Stat(target); err != nil || !fi.IsDir() {
		writeErr(w, http.StatusBadRequest, "folder does not exist")
		return
	}
	if err := s.host.OpenDataDir(target); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) allowedHost(raw string) bool {
	h := extractHost(raw)
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	return s.extraHosts[h]
}

func (s *Server) allowedOrigin(origin, reqHost string) bool {
	if origin == "" {
		return true
	}
	if origin == "null" {
		return s.isDesktop()
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if s.isDesktop() && (u.Scheme == "wails" || h == "wails.localhost") {
		return true
	}
	if !s.isDesktop() && reqHost != "" && !strings.EqualFold(u.Host, strings.TrimSpace(reqHost)) {
		return false
	}
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || s.extraHosts[h]
}

func extractHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(raw); err == nil {
		return strings.ToLower(strings.Trim(h, "[]"))
	}
	return strings.ToLower(strings.Trim(raw, "[]"))
}

func hasJSONContentType(r *http.Request) bool {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		return false
	}
	mt, _, err := mime.ParseMediaType(ct)
	return err == nil && strings.EqualFold(mt, "application/json")
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if !hasJSONContentType(r) {
		writeErr(w, http.StatusUnsupportedMediaType, "content-type must be application/json")
		return false
	}
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return false
	}
	return true
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Header.Get("Content-Type") != "" && !hasJSONContentType(r) {
		writeErr(w, http.StatusUnsupportedMediaType, "content-type must be application/json")
		return false
	}
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return false
	}
	return true
}

func writeStoreErr(w http.ResponseWriter, err error) {
	if errors.Is(err, os.ErrNotExist) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	writeErr(w, http.StatusBadRequest, err.Error())
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
