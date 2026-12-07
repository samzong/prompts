package store

import (
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestPropertyMarkdownFrontmatterRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	alphabet := []string{
		"alpha", "beta:gamma", "quote\"here", "single'quote", "#hash",
		"a, b", "[bracket]", "{var}", "back\\slash", "中文标题", "  spaced  ",
		"---", "|pipe", ">fold", "key: val", "line1\nline2",
	}
	pick := func(n int) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = alphabet[rng.Intn(len(alphabet))]
		}
		return strings.Join(parts, " ")
	}
	for i := 0; i < 200; i++ {
		slug := "cmd-" + string(rune('a'+(i%26)))
		title := strings.TrimSpace(pick(1 + rng.Intn(3)))
		if title == "" {
			title = slug
		}
		desc := ""
		if rng.Intn(2) == 0 {
			desc = strings.TrimSpace(pick(1 + rng.Intn(2)))
		}
		var tags []string
		for k := 0; k < rng.Intn(5); k++ {
			tags = append(tags, pick(1))
		}
		wantTags := cleanTags(tags)
		body := strings.TrimSpace(pick(1 + rng.Intn(4)))
		if rng.Intn(3) == 0 {
			body = "---\n" + body
		}
		if body == "" {
			body = "body"
		}
		var extraFM []string
		if rng.Intn(2) == 0 {
			extraFM = []string{"model: claude-sonnet"}
		}

		raw := formatMarkdownFile(slug, title, desc, tags, body, extraFM)
		doc := parseFrontmatter(string(raw))

		gotTitle := strings.TrimSpace(doc.title)
		if gotTitle == "" {
			gotTitle = slug
		}
		if gotTitle != title {
			t.Fatalf("case %d: title round-trip mismatch: got %q, want %q (raw=%q)", i, gotTitle, title, string(raw))
		}
		if strings.TrimSpace(doc.description) != desc {
			t.Fatalf("case %d: description round-trip mismatch: got %q, want %q (raw=%q)", i, doc.description, desc, string(raw))
		}
		if !slices.Equal(cleanTags(doc.tags), wantTags) {
			t.Fatalf("case %d: tags round-trip mismatch: got %#v, want %#v (raw=%q)", i, cleanTags(doc.tags), wantTags, string(raw))
		}
		if strings.TrimSpace(doc.body) != body {
			t.Fatalf("case %d: body round-trip mismatch: got %q, want %q (raw=%q)", i, doc.body, body, string(raw))
		}
		if len(extraFM) > 0 && !slices.Equal(doc.extraFM, extraFM) {
			t.Fatalf("case %d: extraFM mismatch: got %#v, want %#v", i, doc.extraFM, extraFM)
		}
	}
}

func TestParseFrontmatterDescBlockPreservesBlankLines(t *testing.T) {
	raw := "---\ntitle: Multi\ndescription: |\n  First paragraph\n\n  Second paragraph\nmodel: sonnet\n---\n\nBody text\n"
	doc := parseFrontmatter(raw)
	if doc.description != "First paragraph\n\nSecond paragraph" {
		t.Fatalf("description block lost blank line: got %q", doc.description)
	}
	if !slices.Equal(doc.extraFM, []string{"model: sonnet"}) {
		t.Fatalf("extraFM polluted by description block: got %#v", doc.extraFM)
	}
}

func TestPropertyPlaceholderInvariants(t *testing.T) {
	rng := rand.New(rand.NewSource(99))
	tokens := []string{
		"text ", "{", "}", "{}", "{   }", "{foo}", "{bar}", "{clipboard}", "{CLIPBOARD}",
		"{date}", "{DATE}", "{nested{inner}}", "{\"k\": \"{clipboard}\"}", "{\n}", "plain",
	}
	for i := 0; i < 200; i++ {
		var b strings.Builder
		for k := 0; k < 1+rng.Intn(12); k++ {
			b.WriteString(tokens[rng.Intn(len(tokens))])
		}
		tpl := b.String()
		vars := ExtractVariables(tpl)
		seen := map[string]bool{}
		for _, v := range vars {
			if v == "" || isDynamicVar(v) || seen[v] {
				t.Fatalf("case %d: invalid extracted var %q from %q", i, v, tpl)
			}
			seen[v] = true
		}
		vals := map[string]string{"clipboard": "CLIPVAL"}
		for _, v := range vars {
			vals[v] = "VAL_" + v
		}
		rendered := Render(tpl, vals)
		for _, v := range vars {
			if strings.Contains(rendered, "{"+v+"}") {
				t.Fatalf("case %d: variable %q unreplaced in %q (tpl=%q)", i, v, rendered, tpl)
			}
		}
		if HasDynamicVar(tpl, "clipboard") && !strings.Contains(rendered, "CLIPVAL") {
			t.Fatalf("case %d: HasDynamicVar(clipboard)=true but Render missed it: tpl=%q rendered=%q", i, tpl, rendered)
		}
	}
}

func TestBlockedSourceSymlinkAndConfigSanitization(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix symlink test")
	}
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	linkToEtc := filepath.Join(t.TempDir(), "sneaky-etc")
	if err := os.Symlink("/etc", linkToEtc); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSource(linkToEtc); err == nil {
		t.Fatalf("symlink to /etc must be rejected as source")
	}
	if _, err := s.AddSource("/private/etc"); err == nil {
		t.Fatalf("/private/etc must be rejected as source")
	}
	if runtime.GOOS == "darwin" {
		if _, err := s.AddSource("/library"); err == nil {
			t.Fatalf("case-variant /library must be rejected on macOS")
		}
		if _, err := s.AddSource("/system"); err == nil {
			t.Fatalf("case-variant /system must be rejected on macOS")
		}
	}

	dir2 := t.TempDir()
	validSrc := t.TempDir()
	cfgRaw := `{"sources":["/etc",` + `"` + validSrc + `"` + `],"shortcut":"CmdOrCtrl+Shift+P","shortcutEnabled":true,"theme":"system"}`
	if err := os.WriteFile(filepath.Join(dir2, "config.json"), []byte(cfgRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir2)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if slices.Contains(s2.Settings().Sources, "/etc") {
		t.Fatalf("blocked source /etc in config.json must be stripped on Open")
	}
}

func TestConfigWriteFailureDoesNotMutateInMemoryState(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires non-root unix permissions")
	}
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	extra := t.TempDir()
	before := s.Settings()

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)

	if _, err := s.UpdateSettings(Preferences{
		Shortcut:        "CmdOrCtrl+Shift+K",
		ShortcutEnabled: true,
		Theme:           ThemeDark,
	}); err == nil {
		t.Fatal("expected write error on read-only config dir")
	}
	if s.Settings().Theme != before.Theme || s.Settings().Shortcut != before.Shortcut {
		t.Fatalf("failed UpdateSettings mutated in-memory settings: got %+v, want %+v", s.Settings(), before)
	}

	if _, err := s.AddSource(extra); err == nil {
		t.Fatal("expected write error on AddSource in read-only config dir")
	}
	if slices.Contains(s.Settings().Sources, extra) {
		t.Fatalf("failed AddSource mutated in-memory sources: %+v", s.Settings().Sources)
	}

	if err := s.RemoveSource(before.Sources[0]); err == nil {
		t.Fatal("expected write error on RemoveSource in read-only config dir")
	}
	if !slices.Equal(s.Settings().Sources, before.Sources) {
		t.Fatalf("failed RemoveSource mutated in-memory sources: %+v", s.Settings().Sources)
	}
	_ = os.Chmod(dir, 0o700)

	if err := s.RemoveSource(before.Sources[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePrompt(PromptInput{Title: "bad", Folder: "../../etc", Content: "body"}); err == nil {
		t.Fatal("expected invalid folder error")
	}
	if len(s.Settings().Sources) != 0 {
		t.Fatalf("failed CreatePrompt auto-mounted default source: %+v", s.Settings().Sources)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePrompt(PromptInput{Title: "ok", Content: "body"}); err == nil {
		t.Fatal("expected CreatePrompt to fail when config dir is read-only")
	}
	if len(s.Settings().Sources) != 0 {
		t.Fatalf("CreatePrompt mutated in-memory sources after config write failure: %+v", s.Settings().Sources)
	}
	_ = os.Chmod(dir, 0o700)

	defDir := filepath.Join(dir, "prompts")
	if _, err := s.CreatePrompt(PromptInput{Title: "first", Content: "body"}); err != nil {
		t.Fatalf("CreatePrompt auto-mount failed: %v", err)
	}
	if err := os.RemoveAll(defDir); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.rescanLocked()
	s.mu.Unlock()
	if _, err := s.CreatePrompt(PromptInput{Title: "recreated", Content: "body"}); err != nil {
		t.Fatalf("CreatePrompt must recreate deleted default prompts dir: %v", err)
	}
}

func TestCorruptConfigRecoversAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	corrupt := `{"sources": [broken json`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(corrupt), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "usage.json"), []byte(`{"bad":-10,"good":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("corrupt config.json should recover instead of bricking startup: %v", err)
	}
	defer s.Close()
	bak, err := os.ReadFile(filepath.Join(dir, "config.json.corrupt"))
	if err != nil || string(bak) != corrupt {
		t.Fatalf("corrupt config backup missing or altered: err=%v bak=%q", err, string(bak))
	}
	if s.usage["bad"] != 0 || s.usage["good"] != 3 {
		t.Fatalf("negative usage should be stripped: %+v", s.usage)
	}
}

func TestUsePromptRejectedAfterClose(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreatePrompt(PromptInput{Title: "ping", Content: "pong"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UsePrompt(p.ID, nil); err == nil {
		t.Fatal("expected UsePrompt after Close to fail")
	}
}
