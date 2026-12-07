package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMarkdownSourceRoundTripAndGitCleanUsage(t *testing.T) {
	dataDir := t.TempDir()
	cmdsDir := t.TempDir()
	challengePath := filepath.Join(cmdsDir, "challenge.md")
	original := "Stress-test {claim} using {clipboard} on {date}.\n"
	if err := os.WriteFile(challengePath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	beforeInfo, _ := os.Stat(challengePath)

	s, err := Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	src, err := s.AddSource(cmdsDir)
	if err != nil {
		t.Fatal(err)
	}
	if !src.Valid || src.Count != 1 {
		t.Fatalf("unexpected source: %+v", src)
	}

	p, ok := s.GetPrompt("challenge")
	if !ok || p.Title != "challenge" || p.Slug != "challenge" {
		t.Fatalf("unexpected prompt: %+v", p)
	}
	if len(p.Variables) != 1 || p.Variables[0] != "claim" {
		t.Fatalf("expected only manual variable [claim], got %+v", p.Variables)
	}
	if !HasDynamicVar(p.Content, "clipboard") {
		t.Fatal("expected clipboard dynamic variable detection")
	}

	rendered, err := s.UsePrompt(p.ID, map[string]string{"claim": "cache", "clipboard": "trace log"})
	if err != nil {
		t.Fatal(err)
	}
	wantDate := time.Now().Format("2006-01-02")
	if rendered != "Stress-test cache using trace log on "+wantDate+"." {
		t.Fatalf("unexpected render: %q", rendered)
	}
	afterInfo, _ := os.Stat(challengePath)
	if !afterInfo.ModTime().Equal(beforeInfo.ModTime()) {
		t.Fatal("UsePrompt must never modify the markdown file")
	}

	updated, err := s.UpdatePrompt(p.ID, PromptInput{Title: "challenge", Content: "Updated pure markdown body"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(updated.FilePath)
	if strings.HasPrefix(string(raw), "---\n") {
		t.Fatalf("pure markdown should stay frontmatter-free: %q", string(raw))
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, ok := reopened.GetPrompt("challenge")
	if !ok || got.UsageCount != 1 {
		t.Fatalf("usage count did not persist via usage.json: %+v", got)
	}

	if err := reopened.RemoveSource(cmdsDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(challengePath); err != nil {
		t.Fatalf("RemoveSource must never delete files on disk: %v", err)
	}
}

func TestLegacyDataJSONMigrationPreservesOriginal(t *testing.T) {
	dir := t.TempDir()
	dataJSON := `{"prompts":[{"id":"p1","title":"Code Review","content":"Review {lang}","tags":["dev"],"folderId":"f1","usageCount":3}],"folders":[{"id":"f1","name":"Work"}],"settings":{"shortcut":"CmdOrCtrl+Shift+K","shortcutEnabled":true,"theme":"dark","startAtLogin":true}}`
	if err := os.WriteFile(filepath.Join(dir, "data.json"), []byte(dataJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snap := s.Snapshot()
	if len(snap.Prompts) != 1 || snap.Prompts[0].Title != "Code Review" || snap.Prompts[0].Folder != "work" {
		t.Fatalf("unexpected migrated prompts: %+v", snap.Prompts)
	}
	if len(snap.Prompts[0].Tags) != 1 || snap.Prompts[0].Tags[0] != "dev" || snap.Prompts[0].UsageCount != 3 {
		t.Fatalf("unexpected migrated tags/usage: %+v", snap.Prompts[0])
	}
	if snap.Settings.Theme != "dark" || snap.Settings.Shortcut != "CmdOrCtrl+Shift+K" {
		t.Fatalf("unexpected migrated settings: %+v", snap.Settings)
	}
	if _, err := os.Stat(filepath.Join(dir, "data.json")); err != nil {
		t.Fatalf("original data.json must stay intact: %v", err)
	}
}

func TestSearchRankingAndPathContainment(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.CreatePrompt(PromptInput{Title: "Notes", Content: "challenge snippet here"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePrompt(PromptInput{Title: "challenge", Content: "counter-evidence check", Tags: []string{"review"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePrompt(PromptInput{Title: "challenge-deep", Content: "extended", Tags: []string{"review"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePrompt(PromptInput{Title: "escape", Folder: "../../etc", Content: "bad"}); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := s.CreatePrompt(PromptInput{Title: "hidden", Folder: ".git", Content: "bad"}); err == nil {
		t.Fatal("expected hidden folder rejection")
	}
	if _, err := s.AddSource("/"); err == nil {
		t.Fatal("expected root source rejection")
	}
	if _, err := s.CreatePrompt(PromptInput{Title: "huge", Content: strings.Repeat("a", maxMarkdownBytes+1)}); err == nil {
		t.Fatal("expected size limit error")
	}
	if !HasDynamicVar(`{"clip": "{clipboard}"}`, "clipboard") {
		t.Fatal("HasDynamicVar must find {clipboard} after earlier brace on same line")
	}

	realDir := t.TempDir()
	linkDir := filepath.Join(t.TempDir(), "linked-commands")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	richDoc := "---\ntitle: Rich\ntags: [\"a, b\", ops]\nmodel: claude\n---\n\n---\nBody line\n"
	if err := os.WriteFile(filepath.Join(realDir, "rich.md"), []byte(richDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := s.AddSource(linkDir)
	if err != nil || !src.Valid || src.Count != 1 {
		t.Fatalf("symlinked source scan failed: %+v, err=%v", src, err)
	}
	rich, ok := s.GetPrompt("rich")
	if !ok || len(rich.Tags) != 2 || rich.Tags[0] != "a, b" {
		t.Fatalf("unexpected parsed rich prompt: %+v", rich)
	}
	if _, err := s.UpdatePrompt(rich.ID, PromptInput{Title: "Rich", Tags: rich.Tags, Content: "---\nUpdated body"}); err != nil {
		t.Fatal(err)
	}
	savedRaw, _ := os.ReadFile(filepath.Join(realDir, "rich.md"))
	if !strings.Contains(string(savedRaw), "model: claude") {
		t.Fatalf("unknown frontmatter key was dropped: %s", string(savedRaw))
	}
	reParsed, ok := s.GetPrompt("rich")
	if !ok || !strings.HasPrefix(reParsed.Content, "---\nUpdated body") {
		t.Fatalf("leading horizontal rule was corrupted: %+v", reParsed)
	}

	res := s.Search("challenge", "", "", 20)
	if len(res) != 3 || res[0].Slug != "challenge" || res[1].Slug != "challenge-deep" {
		t.Fatalf("unexpected slug-first ranking: %+v", res)
	}
	tagged := s.Search("", "", "review", 20)
	if len(tagged) != 2 {
		t.Fatalf("unexpected tag filter count: %d", len(tagged))
	}
}

func BenchmarkSearch1000(b *testing.B) {
	s, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	body := "You are an expert assistant. Analyze {input} with {style} tone."
	s.prompts = make([]Prompt, 1000)
	s.index = make([]indexedPrompt, 1000)
	for i := 0; i < 1000; i++ {
		slug := fmt.Sprintf("prompt-%d", i)
		if i%17 == 0 {
			slug = fmt.Sprintf("challenge-%d", i)
		}
		p := Prompt{
			ID:         fmt.Sprintf("id-%d", i),
			Slug:       slug,
			Title:      slug,
			Content:    body,
			Tags:       []string{fmt.Sprintf("tag-%d", i%20)},
			Variables:  []string{"input", "style"},
			UpdatedAt:  now,
			UsageCount: i % 50,
		}
		s.prompts[i] = p
		s.index[i] = buildIndex(p)
	}
	b.ResetTimer()
	for b.Loop() {
		if len(s.Search("challenge", "", "", 20)) == 0 {
			b.Fatal("expected matches")
		}
	}
}
