package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/samzong/prompts/internal/autostart"
	"github.com/samzong/prompts/internal/store"
)

const releaseAPI = "https://api.github.com/repos/samzong/prompts/releases/latest"

type Host interface {
	IsDesktop() bool
	Copy(text string) error
	HidePicker()
	OpenDataDir(dir string) error
	OpenURL(rawURL string) error
	ApplyShortcut(shortcut string, enabled bool) error
}

type Server struct {
	store       *store.Store
	host        Host
	version     string
	releaseURL  string
	extraHosts  map[string]bool
	mux         *http.ServeMux
}

func New(st *store.Store, host Host, assets fs.FS, version string, allowedHosts ...string) http.Handler {
	extra := map[string]bool{}
	for _, h := range allowedHosts {
		if h = strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]")); h != "" {
			extra[h] = true
		}
	}
	s := &Server{store: st, host: host, version: version, releaseURL: releaseAPI, extraHosts: extra, mux: http.NewServeMux()}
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
			if !s.allowedOrigin(r.Header.Get("Origin")) {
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
	s.mux.HandleFunc("POST /api/prompts", s.createPrompt)
	s.mux.HandleFunc("PUT /api/prompts/{id}", s.updatePrompt)
	s.mux.HandleFunc("DELETE /api/prompts/{id}", s.handleDelete(s.store.DeletePrompt))
	s.mux.HandleFunc("POST /api/prompts/{id}/copy", s.copyPrompt)
	s.mux.HandleFunc("POST /api/folders", s.handleNamed(http.StatusCreated, func(_ string, n string) (any, error) { return s.store.CreateFolder(n) }))
	s.mux.HandleFunc("PUT /api/folders/{id}", s.handleNamed(http.StatusOK, func(id, n string) (any, error) { return s.store.RenameFolder(id, n) }))
	s.mux.HandleFunc("DELETE /api/folders/{id}", s.handleDelete(s.store.DeleteFolder))
	s.mux.HandleFunc("POST /api/tags", s.handleNamed(http.StatusCreated, func(_ string, n string) (any, error) { return s.store.CreateTag(n) }))
	s.mux.HandleFunc("PUT /api/tags/{id}", s.handleNamed(http.StatusOK, func(id, n string) (any, error) { return s.store.RenameTag(id, n) }))
	s.mux.HandleFunc("DELETE /api/tags/{id}", s.handleDelete(s.store.DeleteTag))
	s.mux.HandleFunc("PUT /api/settings", s.updateSettings)
	s.mux.HandleFunc("POST /api/open-data-dir", s.openDataDir)
	s.mux.HandleFunc("POST /api/open-url", s.openURL)
	s.mux.HandleFunc("POST /api/picker/hide", func(w http.ResponseWriter, _ *http.Request) {
		if s.host != nil {
			s.host.HidePicker()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	s.mux.HandleFunc("GET /api/update", s.checkUpdate)
	if assets != nil {
		s.mux.Handle("/", http.FileServerFS(assets))
	}
}

func (s *Server) handleNamed(code int, fn func(id, name string) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Name string `json:"name"` }
		if !decodeJSON(w, r, &req) {
			return
		}
		out, err := fn(r.PathValue("id"), req.Name)
		if err != nil {
			writeStoreErr(w, err)
			return
		}
		writeJSON(w, code, out)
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
	writeJSON(w, http.StatusOK, struct {
		store.Data
		Version string `json:"version"`
		DataDir string `json:"dataDir"`
		Desktop bool   `json:"desktop"`
	}{Data: s.store.Snapshot(), Version: s.version, DataDir: s.store.Dir(), Desktop: s.isDesktop()})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	writeJSON(w, http.StatusOK, s.store.Search(q.Get("q"), q.Get("folder"), q.Get("tag"), limit))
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
	var req struct{ Variables map[string]string `json:"variables"` }
	if !decodeOptionalJSON(w, r, &req) {
		return
	}
	content, err := s.store.UsePrompt(r.PathValue("id"), req.Variables)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	copied := s.host != nil && s.host.Copy(content) == nil
	writeJSON(w, http.StatusOK, map[string]any{"content": content, "copied": copied})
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
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) openDataDir(w http.ResponseWriter, _ *http.Request) {
	if s.host == nil {
		writeErr(w, http.StatusNotImplemented, "unavailable in web mode")
		return
	}
	if err := s.host.OpenDataDir(s.store.Dir()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) openURL(w http.ResponseWriter, r *http.Request) {
	var req struct{ URL string `json:"url"` }
	if !decodeJSON(w, r, &req) {
		return
	}
	clean, ok := validateWebURL(req.URL)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid url")
		return
	}
	if s.host == nil {
		writeErr(w, http.StatusNotImplemented, "unavailable in web mode")
		return
	}
	if err := s.host.OpenURL(clean); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.releaseURL, nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "prompts/"+s.version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&rel) != nil {
		writeErr(w, http.StatusBadGateway, "release check failed")
		return
	}
	latest, cur := strings.TrimPrefix(rel.TagName, "v"), strings.TrimPrefix(s.version, "v")
	relURL := ""
	if u, err := url.Parse(rel.HTMLURL); err == nil && u.Scheme == "https" && u.Opaque == "" && strings.EqualFold(u.Hostname(), "github.com") {
		relURL = u.String()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current": cur, "latest": latest, "url": relURL, "homebrew": "brew upgrade --cask prompts",
		"hasUpdate": latest != "" && cur != "dev" && compareSemver(latest, cur) > 0,
	})
}

func validateWebURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Opaque != "" {
		return "", false
	}
	return u.String(), true
}

func compareSemver(a, b string) int {
	pa := strings.Split(strings.SplitN(a, "-", 2)[0], ".")
	pb := strings.Split(strings.SplitN(b, "-", 2)[0], ".")
	for i := 0; i < 3; i++ {
		var na, nb int
		if i < len(pa) {
			na, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			nb, _ = strconv.Atoi(pb[i])
		}
		if na != nb {
			if na > nb {
				return 1
			}
			return -1
		}
	}
	return 0
}

func (s *Server) allowedHost(raw string) bool {
	h := extractHost(raw)
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	return s.extraHosts[h]
}

func (s *Server) allowedOrigin(origin string) bool {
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
