package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func (s *Store) migrateLegacyJSON() string {
	type oldPrompt struct {
		Title       string   `json:"title"`
		Content     string   `json:"content"`
		Description string   `json:"description"`
		Tags        []string `json:"tags"`
		FolderID    string   `json:"folderId"`
		UsageCount  int      `json:"usageCount"`
	}
	type oldFolder struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	type oldData struct {
		Prompts  []oldPrompt `json:"prompts"`
		Folders  []oldFolder `json:"folders"`
		Settings Settings    `json:"settings"`
	}
	var legacy oldData
	loaded := false
	if raw, err := os.ReadFile(filepath.Join(s.dir, "data.json")); err == nil && json.Unmarshal(raw, &legacy) == nil {
		loaded = true
		if legacy.Settings.Shortcut != "" {
			s.settings.Shortcut = legacy.Settings.Shortcut
		}
		if legacy.Settings.Theme != "" {
			s.settings.Theme = legacy.Settings.Theme
		}
		s.settings.ShortcutEnabled = legacy.Settings.ShortcutEnabled
		s.settings.StartAtLogin = legacy.Settings.StartAtLogin
	} else if raw, err := os.ReadFile(filepath.Join(s.dir, "prompts-data", "prompts.json")); err == nil && json.Unmarshal(raw, &legacy.Prompts) == nil {
		loaded = true
		if fraw, err := os.ReadFile(filepath.Join(s.dir, "prompts-data", "folders.json")); err == nil {
			_ = json.Unmarshal(fraw, &legacy.Folders)
		}
	}
	if !loaded || len(legacy.Prompts) == 0 {
		return ""
	}
	folderNames := map[string]string{}
	for _, f := range legacy.Folders {
		if name := slugify(f.Name); name != "" {
			folderNames[f.ID] = name
		}
	}
	dest := filepath.Join(s.dir, "prompts")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return ""
	}
	wrote := false
	for _, p := range legacy.Prompts {
		if strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.Content) == "" {
			continue
		}
		sub := folderNames[p.FolderID]
		filePath, slug, err := uniqueMarkdownPath(dest, sub, p.Title)
		if err != nil {
			continue
		}
		raw := formatMarkdownFile(slug, p.Title, p.Description, p.Tags, p.Content, nil)
		if writeFileAtomic(filePath, raw) == nil {
			wrote = true
			if p.UsageCount > 0 {
				s.usage[promptID(filePath)] = p.UsageCount
			}
		}
	}
	if wrote && len(s.usage) > 0 {
		_ = s.saveUsageLocked()
	}
	if wrote {
		return dest
	}
	return ""
}
