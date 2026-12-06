package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const UncategorizedFilter = "__uncategorized__"

type Prompt struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	Description string    `json:"description,omitempty"`
	Variables   []string  `json:"variables"`
	Tags        []string  `json:"tags"`
	FolderID    string    `json:"folderId,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	UsageCount  int       `json:"usageCount"`
}

type Folder struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Tag struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Settings struct {
	Shortcut        string `json:"shortcut"`
	ShortcutEnabled bool   `json:"shortcutEnabled"`
	Theme           string `json:"theme"`
	StartAtLogin    bool   `json:"startAtLogin"`
}

type Data struct {
	Prompts  []Prompt `json:"prompts"`
	Folders  []Folder `json:"folders"`
	Tags     []Tag    `json:"tags"`
	Settings Settings `json:"settings"`
}

type SearchResult struct {
	Prompt
	Score int `json:"score"`
}

type indexedPrompt struct {
	haystack string
	title    string
	content  string
	desc     string
	tags     []string
}

type Store struct {
	mu       sync.RWMutex
	dir      string
	path     string
	data     Data
	index    []indexedPrompt
	dirty    bool
	timer    *time.Timer
	onChange func()
}

func DefaultSettings() Settings {
	return Settings{Shortcut: "CmdOrCtrl+Shift+P", ShortcutEnabled: true, Theme: "system"}
}

func DefaultDir() string {
	if v := strings.TrimSpace(os.Getenv("PROMPTS_DATA_DIR")); v != "" {
		return v
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
			return filepath.Join(cfg, "com.samzong.prompts")
		}
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "com.samzong.prompts")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "share", "com.samzong.prompts")
	}
	return "prompts-data"
}

func Open(dir string) (*Store, error) {
	if dir == "" {
		dir = DefaultDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dir:  dir,
		path: filepath.Join(dir, "data.json"),
		data: Data{Prompts: []Prompt{}, Folders: []Folder{}, Tags: []Tag{}, Settings: DefaultSettings()},
	}
	if raw, err := os.ReadFile(s.path); err == nil {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	} else if s.migrateLegacy() {
		s.normalize()
		s.rebuildIndex()
		return s, s.saveAtomicLocked()
	}
	s.normalize()
	s.rebuildIndex()
	return s, nil
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) OnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.dirty {
		return nil
	}
	s.dirty = false
	return s.saveAtomicLocked()
}

func (s *Store) Snapshot() Data {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Data{
		Prompts:  make([]Prompt, len(s.data.Prompts)),
		Folders:  slices.Clone(s.data.Folders),
		Tags:     slices.Clone(s.data.Tags),
		Settings: s.data.Settings,
	}
	for i, p := range s.data.Prompts {
		out.Prompts[i] = clonePrompt(p)
	}
	return out
}

func (s *Store) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.Settings
}

func (s *Store) Search(query, folderID, tag string, limit int) []SearchResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	type hit struct{ idx, score int }
	hits := make([]hit, 0, min(len(s.data.Prompts), 32))
	for i := range s.data.Prompts {
		p := &s.data.Prompts[i]
		if folderID != "" && p.FolderID != folderID {
			continue
		}
		if tag == UncategorizedFilter {
			if len(p.Tags) > 0 || p.FolderID != "" {
				continue
			}
		} else if tag != "" && !slices.Contains(p.Tags, tag) {
			continue
		}
		score := 0
		if q != "" {
			idx := &s.index[i]
			if !strings.Contains(idx.haystack, q) {
				continue
			}
			if strings.Contains(idx.title, q) {
				score += 100
				if strings.HasPrefix(idx.title, q) {
					score += 50
				}
			}
			if strings.Contains(idx.content, q) {
				score += 30
			}
			for _, t := range idx.tags {
				if strings.Contains(t, q) {
					score += 20
				}
			}
			if idx.desc != "" && strings.Contains(idx.desc, q) {
				score += 10
			}
			if score == 0 {
				continue
			}
		}
		hits = append(hits, hit{i, score})
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.score != b.score {
			return b.score - a.score
		}
		pa, pb := &s.data.Prompts[a.idx], &s.data.Prompts[b.idx]
		if pa.UsageCount != pb.UsageCount {
			return pb.UsageCount - pa.UsageCount
		}
		if !pa.UpdatedAt.Equal(pb.UpdatedAt) {
			if pa.UpdatedAt.After(pb.UpdatedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(pa.Title, pb.Title)
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]SearchResult, len(hits))
	for i, h := range hits {
		out[i] = SearchResult{Prompt: clonePrompt(s.data.Prompts[h.idx]), Score: h.score}
	}
	return out
}

func (s *Store) GetPrompt(idOrTitle string) (Prompt, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.data.Prompts {
		if p.ID == idOrTitle {
			return clonePrompt(p), true
		}
	}
	lower := strings.ToLower(strings.TrimSpace(idOrTitle))
	for _, p := range s.data.Prompts {
		if strings.ToLower(p.Title) == lower {
			return clonePrompt(p), true
		}
	}
	return Prompt{}, false
}

func (s *Store) CreatePrompt(in Prompt) (Prompt, error) {
	in.Title, in.Content, in.Description = strings.TrimSpace(in.Title), strings.TrimSpace(in.Content), strings.TrimSpace(in.Description)
	if in.Title == "" || in.Content == "" {
		return Prompt{}, errors.New("title and content are required")
	}
	now := time.Now().UTC()
	p := Prompt{
		ID: newID(), Title: in.Title, Content: in.Content, Description: in.Description,
		Variables: ExtractVariables(in.Content), Tags: cleanTags(in.Tags), FolderID: strings.TrimSpace(in.FolderID),
		CreatedAt: now, UpdatedAt: now,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Prompts = append(s.data.Prompts, p)
	s.index = append(s.index, buildIndex(p))
	return clonePrompt(p), s.saveAndNotifyLocked()
}

func (s *Store) UpdatePrompt(id string, in Prompt) (Prompt, error) {
	in.Title, in.Content, in.Description = strings.TrimSpace(in.Title), strings.TrimSpace(in.Content), strings.TrimSpace(in.Description)
	if in.Title == "" || in.Content == "" {
		return Prompt{}, errors.New("title and content are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.data.Prompts, func(p Prompt) bool { return p.ID == id })
	if idx < 0 {
		return Prompt{}, os.ErrNotExist
	}
	cur := s.data.Prompts[idx]
	cur.Title, cur.Content, cur.Description = in.Title, in.Content, in.Description
	cur.Tags, cur.FolderID = cleanTags(in.Tags), strings.TrimSpace(in.FolderID)
	cur.Variables, cur.UpdatedAt = ExtractVariables(cur.Content), time.Now().UTC()
	s.data.Prompts[idx] = cur
	s.index[idx] = buildIndex(cur)
	return clonePrompt(cur), s.saveAndNotifyLocked()
}

func (s *Store) DeletePrompt(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.data.Prompts, func(p Prompt) bool { return p.ID == id })
	if idx < 0 {
		return os.ErrNotExist
	}
	s.data.Prompts = slices.Delete(s.data.Prompts, idx, idx+1)
	s.index = slices.Delete(s.index, idx, idx+1)
	return s.saveAndNotifyLocked()
}

func (s *Store) UsePrompt(id string, vars map[string]string) (string, error) {
	s.mu.Lock()
	idx := slices.IndexFunc(s.data.Prompts, func(p Prompt) bool { return p.ID == id })
	if idx < 0 {
		s.mu.Unlock()
		return "", os.ErrNotExist
	}
	s.data.Prompts[idx].UsageCount++
	content := Render(s.data.Prompts[idx].Content, vars)
	s.dirty = true
	if s.timer != nil {
		s.timer.Reset(2 * time.Second)
	} else {
		s.timer = time.AfterFunc(2*time.Second, func() {
			s.mu.Lock()
			if s.dirty {
				s.dirty = false
				_ = s.saveAtomicLocked()
			}
			s.mu.Unlock()
		})
	}
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return content, nil
}

func (s *Store) CreateFolder(name string) (Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Folder{}, errors.New("folder name is required")
	}
	now := time.Now().UTC()
	f := Folder{ID: newID(), Name: name, CreatedAt: now, UpdatedAt: now}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Folders = append(s.data.Folders, f)
	return f, s.saveAndNotifyLocked()
}

func (s *Store) RenameFolder(id, name string) (Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Folder{}, errors.New("folder name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.data.Folders, func(f Folder) bool { return f.ID == id })
	if idx < 0 {
		return Folder{}, os.ErrNotExist
	}
	s.data.Folders[idx].Name, s.data.Folders[idx].UpdatedAt = name, time.Now().UTC()
	return s.data.Folders[idx], s.saveAndNotifyLocked()
}

func (s *Store) DeleteFolder(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.data.Folders, func(f Folder) bool { return f.ID == id })
	if idx < 0 {
		return os.ErrNotExist
	}
	s.data.Folders = slices.Delete(s.data.Folders, idx, idx+1)
	now := time.Now().UTC()
	for i := range s.data.Prompts {
		if s.data.Prompts[i].FolderID == id {
			s.data.Prompts[i].FolderID, s.data.Prompts[i].UpdatedAt = "", now
		}
	}
	return s.saveAndNotifyLocked()
}

func (s *Store) CreateTag(name string) (Tag, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Tag{}, errors.New("tag name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.data.Tags {
		if strings.EqualFold(existing.Name, name) {
			return existing, nil
		}
	}
	now := time.Now().UTC()
	t := Tag{ID: newID(), Name: name, CreatedAt: now, UpdatedAt: now}
	s.data.Tags = append(s.data.Tags, t)
	return t, s.saveAndNotifyLocked()
}

func (s *Store) RenameTag(id, name string) (Tag, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Tag{}, errors.New("tag name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.data.Tags, func(t Tag) bool { return t.ID == id })
	if idx < 0 {
		return Tag{}, os.ErrNotExist
	}
	oldName := s.data.Tags[idx].Name
	s.data.Tags[idx].Name, s.data.Tags[idx].UpdatedAt = name, time.Now().UTC()
	s.rewritePromptTagLocked(oldName, name)
	return s.data.Tags[idx], s.saveAndNotifyLocked()
}

func (s *Store) DeleteTag(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.data.Tags, func(t Tag) bool { return t.ID == id })
	if idx < 0 {
		return os.ErrNotExist
	}
	oldName := s.data.Tags[idx].Name
	s.data.Tags = slices.Delete(s.data.Tags, idx, idx+1)
	s.rewritePromptTagLocked(oldName, "")
	return s.saveAndNotifyLocked()
}

func (s *Store) UpdateSettings(in Settings) (Settings, error) {
	in.Shortcut = NormalizeShortcut(in.Shortcut)
	if in.Theme != "light" && in.Theme != "dark" && in.Theme != "system" {
		in.Theme = "system"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings = in
	return in, s.saveAndNotifyLocked()
}

func ExtractVariables(content string) []string {
	vars := []string{}
	for i := 0; i < len(content); i++ {
		if content[i] != '{' {
			continue
		}
		end := strings.IndexByte(content[i+1:], '}')
		if end < 0 {
			break
		}
		raw := content[i+1 : i+1+end]
		if strings.ContainsAny(raw, "{\r\n") {
			continue
		}
		if name := strings.TrimSpace(raw); name != "" && !slices.Contains(vars, name) {
			vars = append(vars, name)
		}
		i += end + 1
	}
	return vars
}

func Render(content string, vars map[string]string) string {
	if len(vars) == 0 {
		return content
	}
	var b strings.Builder
	b.Grow(len(content))
	for i := 0; i < len(content); i++ {
		if content[i] == '{' {
			if end := strings.IndexByte(content[i+1:], '}'); end >= 0 {
				raw := content[i+1 : i+1+end]
				if !strings.ContainsAny(raw, "{\r\n") {
					if val, ok := vars[strings.TrimSpace(raw)]; ok && val != "" {
						b.WriteString(val)
						i += end + 1
						continue
					}
				}
			}
		}
		b.WriteByte(content[i])
	}
	return b.String()
}

func NormalizeShortcut(raw string) string {
	var out []string
	for _, p := range strings.Split(strings.TrimSpace(raw), "+") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		switch strings.ToLower(p) {
		case "commandorcontrol", "cmdorctrl":
			out = append(out, "CmdOrCtrl")
		case "cmd", "command", "meta":
			out = append(out, "Cmd")
		case "ctrl", "control":
			out = append(out, "Ctrl")
		case "alt", "option":
			out = append(out, "Alt")
		case "shift":
			out = append(out, "Shift")
		default:
			if len(p) == 1 {
				out = append(out, strings.ToUpper(p))
			} else {
				out = append(out, p)
			}
		}
	}
	return strings.Join(out, "+")
}

func (s *Store) rewritePromptTagLocked(oldName, newName string) {
	now := time.Now().UTC()
	for i := range s.data.Prompts {
		if !slices.Contains(s.data.Prompts[i].Tags, oldName) {
			continue
		}
		next := make([]string, 0, len(s.data.Prompts[i].Tags))
		for _, t := range s.data.Prompts[i].Tags {
			if t != oldName {
				next = append(next, t)
			} else if newName != "" {
				next = append(next, newName)
			}
		}
		s.data.Prompts[i].Tags = cleanTags(next)
		s.data.Prompts[i].UpdatedAt = now
		s.index[i] = buildIndex(s.data.Prompts[i])
	}
}

func (s *Store) migrateLegacy() bool {
	found := false
	read := func(rel string, dst any) {
		if raw, err := os.ReadFile(filepath.Join(s.dir, rel)); err == nil && json.Unmarshal(raw, dst) == nil {
			found = true
		}
	}
	read("prompts-data/prompts.json", &s.data.Prompts)
	read("prompts-data/folders.json", &s.data.Folders)
	read("prompts-data/tags.json", &s.data.Tags)
	var legacy struct {
		GlobalShortcut struct {
			QuickPicker string `json:"quickPicker"`
			Enabled     *bool  `json:"enabled"`
		} `json:"globalShortcut"`
		Appearance struct{ Theme string `json:"theme"` }        `json:"appearance"`
		General    struct{ StartAtLogin bool `json:"startAtLogin"` } `json:"general"`
	}
	if raw, err := os.ReadFile(filepath.Join(s.dir, "prompts", "settings.json")); err == nil && json.Unmarshal(raw, &legacy) == nil {
		found = true
		if legacy.GlobalShortcut.QuickPicker != "" {
			s.data.Settings.Shortcut = NormalizeShortcut(legacy.GlobalShortcut.QuickPicker)
		}
		if legacy.GlobalShortcut.Enabled != nil {
			s.data.Settings.ShortcutEnabled = *legacy.GlobalShortcut.Enabled
		}
		if legacy.Appearance.Theme != "" {
			s.data.Settings.Theme = legacy.Appearance.Theme
		}
		s.data.Settings.StartAtLogin = legacy.General.StartAtLogin
	}
	return found
}

func (s *Store) normalize() {
	if s.data.Prompts == nil {
		s.data.Prompts = []Prompt{}
	}
	if s.data.Folders == nil {
		s.data.Folders = []Folder{}
	}
	if s.data.Tags == nil {
		s.data.Tags = []Tag{}
	}
	for i := range s.data.Prompts {
		if s.data.Prompts[i].ID == "" {
			s.data.Prompts[i].ID = newID()
		}
		s.data.Prompts[i].Tags = cleanTags(s.data.Prompts[i].Tags)
		s.data.Prompts[i].Variables = ExtractVariables(s.data.Prompts[i].Content)
	}
	if s.data.Settings.Theme != "light" && s.data.Settings.Theme != "dark" && s.data.Settings.Theme != "system" {
		s.data.Settings.Theme = "system"
	}
	if s.data.Settings.Shortcut == "" && s.data.Settings.ShortcutEnabled {
		s.data.Settings.Shortcut = DefaultSettings().Shortcut
	} else {
		s.data.Settings.Shortcut = NormalizeShortcut(s.data.Settings.Shortcut)
	}
}

func (s *Store) rebuildIndex() {
	s.index = make([]indexedPrompt, len(s.data.Prompts))
	for i, p := range s.data.Prompts {
		s.index[i] = buildIndex(p)
	}
}

func buildIndex(p Prompt) indexedPrompt {
	title, content, desc := strings.ToLower(p.Title), strings.ToLower(p.Content), strings.ToLower(p.Description)
	tags := make([]string, len(p.Tags))
	for i, t := range p.Tags {
		tags[i] = strings.ToLower(t)
	}
	var b strings.Builder
	b.Grow(len(title) + len(desc) + len(content) + len(tags)*12 + 4)
	b.WriteString(title)
	b.WriteByte(0)
	b.WriteString(desc)
	for _, t := range tags {
		b.WriteByte(0)
		b.WriteString(t)
	}
	b.WriteByte(0)
	b.WriteString(content)
	return indexedPrompt{haystack: b.String(), title: title, content: content, desc: desc, tags: tags}
}

func (s *Store) saveAndNotifyLocked() error {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.dirty = false
	if err := s.saveAtomicLocked(); err != nil {
		return err
	}
	if cb := s.onChange; cb != nil {
		go cb()
	}
	return nil
}

func (s *Store) saveAtomicLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "data-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

func cleanTags(in []string) []string {
	out := make([]string, 0, len(in))
	for _, t := range in {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func clonePrompt(p Prompt) Prompt {
	p.Variables = slices.Clone(p.Variables)
	p.Tags = slices.Clone(p.Tags)
	return p
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	s := hex.EncodeToString(b[:])
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
}
