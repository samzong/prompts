package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"testing"

	"github.com/samzong/prompts/internal/store"
)

type fakeHost struct {
	clipboard   string
	copied      string
	pasted      string
	axTrusted   bool
	shortcut    string
	enabled     bool
	shortcutErr error
	theme       store.Theme
	pickedDir   string
}

func (f *fakeHost) ReadClipboard() string { return f.clipboard }
func (f *fakeHost) Copy(text string) error {
	f.copied = text
	return nil
}
func (f *fakeHost) Paste(text string) (bool, bool, error) {
	f.copied = text
	if !f.axTrusted {
		return false, true, nil
	}
	f.pasted = text
	return true, false, nil
}
func (f *fakeHost) HidePicker()                   {}
func (f *fakeHost) OpenDataDir(string) error      { return nil }
func (f *fakeHost) PickSourceDir() (string, error) { return f.pickedDir, nil }
func (f *fakeHost) AccessibilityTrusted() bool    { return f.axTrusted }
func (f *fakeHost) PromptAccessibility() bool     { return f.axTrusted }
func (f *fakeHost) ApplyTheme(theme store.Theme)  { f.theme = theme }
func (f *fakeHost) ApplyShortcut(shortcut string, enabled bool) error {
	if f.shortcutErr != nil {
		return f.shortcutErr
	}
	f.shortcut = shortcut
	f.enabled = enabled
	return nil
}

func TestAPICRUDSearchPasteAndSecurityGuards(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	host := &fakeHost{clipboard: "panic: nil pointer", axTrusted: true}
	h := New(st, host, nil, "0.2.0")

	badReq := httptest.NewRequest(http.MethodPost, "/api/prompts", bytes.NewBufferString(`{"title":"x","content":"y"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("Origin", "https://evil.example")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", badRec.Code)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/prompts", bytes.NewBufferString(`{"title":"debug","content":"Audit {pkg}: {clipboard}","tags":["go"]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://wails.localhost")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created store.Prompt
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	searchReq := httptest.NewRequest(http.MethodGet, "/api/search?q=debug&limit=10", nil)
	searchRec := httptest.NewRecorder()
	h.ServeHTTP(searchRec, searchReq)
	if searchRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", searchRec.Code)
	}
	var results []store.SearchResult
	if err := json.Unmarshal(searchRec.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].ID != created.ID {
		t.Fatalf("unexpected search results: %+v", results)
	}

	pasteReq := httptest.NewRequest(http.MethodPost, "/api/prompts/"+created.ID+"/copy", bytes.NewBufferString(`{"variables":{"pkg":"store"},"paste":true}`))
	pasteReq.ContentLength = -1
	pasteReq.Header.Set("Content-Type", "application/json")
	pasteRec := httptest.NewRecorder()
	h.ServeHTTP(pasteRec, pasteReq)
	if pasteRec.Code != http.StatusOK || host.copied != "Audit store: panic: nil pointer" {
		t.Fatalf("expected clipboard injection + copy/paste, got %d / copied=%q", pasteRec.Code, host.copied)
	}

	themeReq := httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewBufferString(`{"shortcut":"CmdOrCtrl+Shift+P","shortcutEnabled":true,"autoPaste":true,"theme":"light","sources":["/etc"]}`))
	themeReq.Header.Set("Content-Type", "application/json")
	themeRec := httptest.NewRecorder()
	h.ServeHTTP(themeRec, themeReq)
	if themeRec.Code != http.StatusOK || host.theme != "light" {
		t.Fatalf("expected theme callback, got %d / theme=%q", themeRec.Code, host.theme)
	}
	for _, s := range st.Settings().Sources {
		if s == "/etc" {
			t.Fatal("PUT /api/settings must not modify sources")
		}
	}

	extraDir := t.TempDir()
	addSrc := httptest.NewRequest(http.MethodPost, "/api/sources", bytes.NewBufferString(`{"path":`+jsonString(extraDir)+`}`))
	addSrc.Header.Set("Content-Type", "application/json")
	addRec := httptest.NewRecorder()
	h.ServeHTTP(addRec, addSrc)
	if addRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on addSource, got %d: %s", addRec.Code, addRec.Body.String())
	}

	host.shortcutErr = errors.New("shortcut already taken")
	setReq := httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewBufferString(`{"shortcut":"CmdOrCtrl+Shift+X","shortcutEnabled":true,"theme":"dark"}`))
	setReq.Header.Set("Content-Type", "application/json")
	setRec := httptest.NewRecorder()
	h.ServeHTTP(setRec, setReq)
	if setRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on rejected shortcut, got %d", setRec.Code)
	}
	crossSite := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	crossRec := httptest.NewRecorder()
	h.ServeHTTP(crossRec, crossSite)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site: cross-site, got %d", crossRec.Code)
	}

	textPlain := httptest.NewRequest(http.MethodPost, "/api/prompts", bytes.NewBufferString(`{"title":"x","content":"y"}`))
	textPlain.Header.Set("Content-Type", "text/plain")
	textRec := httptest.NewRecorder()
	h.ServeHTTP(textRec, textPlain)
	if textRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain POST, got %d", textRec.Code)
	}

	if st.Settings().Shortcut == "CmdOrCtrl+Shift+X" {
		t.Fatal("failed shortcut update must not persist")
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestUpdateSettingsRollsBackShortcutWhenPersistFails(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires non-root unix permissions")
	}
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	host := &fakeHost{shortcut: "CmdOrCtrl+Shift+P", enabled: true}
	h := New(st, host, nil, "0.2.0")

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)

	req := httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewBufferString(`{"shortcut":"CmdOrCtrl+Shift+K","shortcutEnabled":true,"theme":"dark"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when config dir is read-only, got %d", rec.Code)
	}
	if host.shortcut != "CmdOrCtrl+Shift+P" {
		t.Fatalf("shortcut was not rolled back on store failure: got %q", host.shortcut)
	}
}

func TestSearchReturnsAllPromptsWithoutDefaultCap(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for i := 0; i < 25; i++ {
		if _, err := st.CreatePrompt(store.PromptInput{
			Title:   fmt.Sprintf("Prompt %02d", i),
			Content: fmt.Sprintf("Body for prompt %02d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	h := New(st, &fakeHost{}, nil, "0.2.0")

	for _, tc := range []struct {
		name string
		url  string
		want int
	}{
		{name: "unlimited default", url: "/api/search?q=", want: 25},
		{name: "limit above 200", url: "/api/search?q=&limit=250", want: 25},
		{name: "explicit positive limit", url: "/api/search?q=&limit=7", want: 7},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.url, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", tc.name, rec.Code)
		}
		var results []store.SearchResult
		if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(results) != tc.want {
			t.Fatalf("%s: got %d results, want %d", tc.name, len(results), tc.want)
		}
	}
}
