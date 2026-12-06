package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacyMigrationPreservesFilesAndLoadsData(t *testing.T) {
	dir := t.TempDir()
	legacyData := filepath.Join(dir, "prompts-data")
	legacySettings := filepath.Join(dir, "prompts")
	if err := os.MkdirAll(legacyData, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(legacySettings, 0o755); err != nil {
		t.Fatal(err)
	}
	promptsJSON := `[{"id":"p1","title":"Code Review","content":"Review {lang} for {goal}","tags":["dev"],"folderId":"f1","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z","usageCount":4}]`
	foldersJSON := `[{"id":"f1","name":"Work","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}]`
	settingsJSON := `{"globalShortcut":{"quickPicker":"CommandOrControl+Shift+K","enabled":true},"appearance":{"theme":"dark"},"general":{"startAtLogin":true}}`
	if err := os.WriteFile(filepath.Join(legacyData, "prompts.json"), []byte(promptsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyData, "folders.json"), []byte(foldersJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacySettings, "settings.json"), []byte(settingsJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	snap := s.Snapshot()
	if len(snap.Prompts) != 1 || snap.Prompts[0].Title != "Code Review" {
		t.Fatalf("unexpected migrated prompts: %+v", snap.Prompts)
	}
	if len(snap.Prompts[0].Variables) != 2 || snap.Prompts[0].Variables[0] != "lang" || snap.Prompts[0].Variables[1] != "goal" {
		t.Fatalf("unexpected variables: %+v", snap.Prompts[0].Variables)
	}
	if len(snap.Folders) != 1 || snap.Folders[0].Name != "Work" {
		t.Fatalf("unexpected folders: %+v", snap.Folders)
	}
	if len(snap.Prompts[0].Tags) != 1 || snap.Prompts[0].Tags[0] != "dev" {
		t.Fatalf("unexpected prompt tags: %+v", snap.Prompts[0].Tags)
	}
	if snap.Settings.Shortcut != "CmdOrCtrl+Shift+K" || snap.Settings.Theme != "dark" || !snap.Settings.StartAtLogin {
		t.Fatalf("unexpected settings: %+v", snap.Settings)
	}
	if _, err := os.Stat(filepath.Join(legacyData, "prompts.json")); err != nil {
		t.Fatalf("legacy file must be preserved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data.json")); err != nil {
		t.Fatalf("data.json must be written: %v", err)
	}
}

func TestPersistenceCascadeAndUseFlush(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := s.CreateFolder("Engineering")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreatePrompt(Prompt{
		Title:    "Refactor Helper",
		Content:  "Rewrite {file.go} with {goal}",
		Tags:     []string{"golang"},
		FolderID: folder.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := s.UsePrompt(p.ID, map[string]string{"file.go": "main.go", "goal": "speed"})
	if err != nil {
		t.Fatal(err)
	}
	if rendered != "Rewrite main.go with speed" {
		t.Fatalf("unexpected rendered content: %q", rendered)
	}
	if got := Render("Hello { name } and {keep}", map[string]string{"name": "Go", "keep": ""}); got != "Hello Go and {keep}" {
		t.Fatalf("unexpected padded/empty variable render: %q", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, ok := reopened.GetPrompt(p.ID)
	if !ok || got.UsageCount != 1 {
		t.Fatalf("usage count did not flush on Close: %+v", got)
	}
	if err := reopened.DeleteFolder(folder.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = reopened.GetPrompt(p.ID)
	if got.FolderID != "" {
		t.Fatalf("deleting folder did not clear prompt folderId: %+v", got)
	}
}

func TestSearchRankingAndTagFilter(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, _ = s.CreatePrompt(Prompt{Title: "Notes", Content: "code snippet here"})
	_, _ = s.CreatePrompt(Prompt{Title: "Code Review", Content: "inspect diff", Tags: []string{"dev"}})
	_, _ = s.CreatePrompt(Prompt{Title: "My Code Helper", Content: "general", Tags: []string{"dev"}})

	res := s.Search("code", "", "", 20)
	if len(res) != 3 || res[0].Title != "Code Review" || res[1].Title != "My Code Helper" || res[2].Title != "Notes" {
		t.Fatalf("unexpected ranking order: %+v", res)
	}
	tagged := s.Search("", "", "dev", 20)
	if len(tagged) != 2 {
		t.Fatalf("unexpected tag filter result: %+v", tagged)
	}
}

func seedBenchmarkStore(b *testing.B, n int) (*Store, string) {
	b.Helper()
	s, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now().UTC()
	body := "You are an expert assistant. Please analyze {input} with {style} tone.\n" +
		strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit. ", 8)
	s.data.Prompts = make([]Prompt, n)
	for i := 0; i < n; i++ {
		suffix := "summary"
		if i%17 == 0 {
			suffix = "code review"
		}
		tag2 := "writing"
		if i%7 == 0 {
			tag2 = "coding"
		}
		s.data.Prompts[i] = Prompt{
			ID:          fmt.Sprintf("id-%d", i),
			Title:       fmt.Sprintf("Prompt Title %d %s", i, suffix),
			Description: fmt.Sprintf("Description for prompt number %d", i),
			Content:     body,
			Tags:        []string{fmt.Sprintf("tag-%d", i%20), tag2},
			Variables:   []string{"input", "style"},
			CreatedAt:   now,
			UpdatedAt:   now,
			UsageCount:  i % 50,
		}
	}
	s.rebuildIndex()
	return s, "id-0"
}

func BenchmarkSearch1000(b *testing.B) {
	s, _ := seedBenchmarkStore(b, 1000)
	defer s.Close()
	b.ResetTimer()
	for b.Loop() {
		res := s.Search("code", "", "", 20)
		if len(res) == 0 {
			b.Fatal("expected matches")
		}
	}
}

func BenchmarkSearch5000(b *testing.B) {
	s, _ := seedBenchmarkStore(b, 5000)
	defer s.Close()
	b.ResetTimer()
	for b.Loop() {
		res := s.Search("code", "", "", 20)
		if len(res) == 0 {
			b.Fatal("expected matches")
		}
	}
}

func BenchmarkUsePrompt5000(b *testing.B) {
	s, id := seedBenchmarkStore(b, 5000)
	defer s.Close()
	b.ResetTimer()
	for b.Loop() {
		if _, err := s.UsePrompt(id, nil); err != nil {
			b.Fatal(err)
		}
	}
}
