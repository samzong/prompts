package store

import (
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

type Prompt struct {
	ID          string    `json:"id"`
	Slug        string    `json:"slug"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	Description string    `json:"description,omitempty"`
	Variables   []string  `json:"variables"`
	Tags        []string  `json:"tags"`
	Source      string    `json:"source"`
	Folder      string    `json:"folder,omitempty"`
	RelPath     string    `json:"relPath"`
	FilePath    string    `json:"filePath"`
	UpdatedAt   time.Time `json:"updatedAt"`
	UsageCount  int       `json:"usageCount"`
}

type Source struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Valid bool   `json:"valid"`
}

type Settings struct {
	Sources         []string `json:"sources"`
	Shortcut        string   `json:"shortcut"`
	ShortcutEnabled bool     `json:"shortcutEnabled"`
	AutoPaste       bool     `json:"autoPaste"`
	Theme           string   `json:"theme"`
	StartAtLogin    bool     `json:"startAtLogin"`
}

type Data struct {
	Prompts  []Prompt `json:"prompts"`
	Sources  []Source `json:"sources"`
	Settings Settings `json:"settings"`
}

type SearchResult struct {
	Prompt
	Score int `json:"score"`
}

type indexedPrompt struct {
	haystack string
	slug     string
	title    string
	content  string
	desc     string
	tags     []string
}

type Store struct {
	mu          sync.RWMutex
	dir         string
	configPath  string
	usagePath   string
	settings    Settings
	usage       map[string]int
	prompts     []Prompt
	sources     []Source
	index       []indexedPrompt
	fingerprint string
	dirtyUsage  bool
	timer       *time.Timer
	onChange    func()
	stopCh      chan struct{}
	closeOnce   sync.Once
}

func DefaultSettings() Settings {
	return Settings{
		Shortcut:        "CmdOrCtrl+Shift+P",
		ShortcutEnabled: true,
		AutoPaste:       runtime.GOOS == "darwin",
		Theme:           "system",
	}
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
	isolated := dir != "" || strings.TrimSpace(os.Getenv("PROMPTS_DATA_DIR")) != ""
	if dir == "" {
		dir = DefaultDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dir:        dir,
		configPath: filepath.Join(dir, "config.json"),
		usagePath:  filepath.Join(dir, "usage.json"),
		settings:   DefaultSettings(),
		usage:      map[string]int{},
		stopCh:     make(chan struct{}),
	}
	if raw, err := os.ReadFile(s.usagePath); err == nil {
		_ = json.Unmarshal(raw, &s.usage)
		if s.usage == nil {
			s.usage = map[string]int{}
		}
	}
	if raw, err := os.ReadFile(s.configPath); err == nil {
		if err := json.Unmarshal(raw, &s.settings); err != nil {
			return nil, err
		}
		s.normalizeSettings()
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	} else {
		s.bootstrapFirstRun(isolated)
		if err := s.saveConfigLocked(); err != nil {
			return nil, err
		}
	}
	s.rescanLocked()
	s.fingerprint = sourceFingerprint(s.settings.Sources)
	go s.watchLoop()
	return s, nil
}

func (s *Store) bootstrapFirstRun(isolated bool) {
	if !isolated {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			agentCmds := filepath.Join(home, ".agents", "commands")
			if fi, err := os.Stat(agentCmds); err == nil && fi.IsDir() {
				s.settings.Sources = append(s.settings.Sources, agentCmds)
			}
		}
	}
	if migratedDir := s.migrateLegacyJSON(); migratedDir != "" {
		if !slices.Contains(s.settings.Sources, migratedDir) {
			s.settings.Sources = append(s.settings.Sources, migratedDir)
		}
	}
	if len(s.settings.Sources) == 0 {
		def := filepath.Join(s.dir, "prompts")
		_ = os.MkdirAll(def, 0o755)
		s.settings.Sources = []string{def}
	}
	s.normalizeSettings()
}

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
		raw := formatMarkdownFile(slug, p.Title, p.Description, p.Tags, p.Content)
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

func (s *Store) watchLoop() {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.mu.RLock()
			srcs := slices.Clone(s.settings.Sources)
			prevFP := s.fingerprint
			s.mu.RUnlock()
			nextFP := sourceFingerprint(srcs)
			if nextFP == prevFP {
				continue
			}
			s.mu.Lock()
			s.rescanLocked()
			s.fingerprint = nextFP
			cb := s.onChange
			s.mu.Unlock()
			if cb != nil {
				go cb()
			}
		}
	}
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) OnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Store) Close() error {
	s.closeOnce.Do(func() { close(s.stopCh) })
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.dirtyUsage {
		return nil
	}
	s.dirtyUsage = false
	return s.saveUsageLocked()
}

func (s *Store) Reload() {
	s.mu.Lock()
	s.rescanLocked()
	s.fingerprint = sourceFingerprint(s.settings.Sources)
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
}

func (s *Store) Snapshot() Data {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Data{
		Prompts:  make([]Prompt, len(s.prompts)),
		Sources:  slices.Clone(s.sources),
		Settings: s.cloneSettingsLocked(),
	}
	for i, p := range s.prompts {
		out.Prompts[i] = clonePrompt(p)
	}
	return out
}

func (s *Store) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cloneSettingsLocked()
}

func (s *Store) cloneSettingsLocked() Settings {
	cfg := s.settings
	cfg.Sources = slices.Clone(s.settings.Sources)
	return cfg
}

func (s *Store) Search(query, source, tag string, limit int) []SearchResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	type hit struct{ idx, score int }
	hits := make([]hit, 0, min(len(s.prompts), 32))
	for i := range s.prompts {
		p := &s.prompts[i]
		if source != "" && p.Source != source && !strings.EqualFold(filepath.Base(p.Source), source) && !strings.EqualFold(p.Folder, source) {
			continue
		}
		if tag != "" && !slices.Contains(p.Tags, tag) {
			continue
		}
		score := 0
		if q != "" {
			idx := &s.index[i]
			if !strings.Contains(idx.haystack, q) {
				continue
			}
			if idx.slug == q {
				score += 200
			} else if strings.HasPrefix(idx.slug, q) {
				score += 150
			} else if strings.Contains(idx.slug, q) {
				score += 120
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
		pa, pb := &s.prompts[a.idx], &s.prompts[b.idx]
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
		out[i] = SearchResult{Prompt: clonePrompt(s.prompts[h.idx]), Score: h.score}
	}
	return out
}

func (s *Store) GetPrompt(idOrSlug string) (Prompt, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.prompts {
		if p.ID == idOrSlug {
			return clonePrompt(p), true
		}
	}
	lower := strings.ToLower(strings.TrimSpace(idOrSlug))
	for _, p := range s.prompts {
		if strings.ToLower(p.Slug) == lower || strings.ToLower(p.Title) == lower {
			return clonePrompt(p), true
		}
	}
	return Prompt{}, false
}

func (s *Store) AddSource(rawPath string) (Source, error) {
	abs, err := expandSourcePath(rawPath)
	if err != nil {
		return Source{}, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Source{}, errors.New("folder does not exist")
		}
		return Source{}, err
	}
	if !fi.IsDir() {
		return Source{}, errors.New("path is not a folder")
	}
	s.mu.Lock()
	if !slices.Contains(s.settings.Sources, abs) {
		s.settings.Sources = append(s.settings.Sources, abs)
	}
	if err := s.saveConfigLocked(); err != nil {
		s.mu.Unlock()
		return Source{}, err
	}
	s.rescanLocked()
	s.fingerprint = sourceFingerprint(s.settings.Sources)
	var found Source
	for _, src := range s.sources {
		if src.Path == abs {
			found = src
			break
		}
	}
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return found, nil
}

func (s *Store) RemoveSource(rawPath string) error {
	abs, err := expandSourcePath(rawPath)
	if err != nil {
		return err
	}
	s.mu.Lock()
	idx := slices.Index(s.settings.Sources, abs)
	if idx < 0 {
		idx = slices.Index(s.settings.Sources, strings.TrimSpace(rawPath))
	}
	if idx < 0 {
		s.mu.Unlock()
		return os.ErrNotExist
	}
	s.settings.Sources = slices.Delete(s.settings.Sources, idx, idx+1)
	if err := s.saveConfigLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.rescanLocked()
	s.fingerprint = sourceFingerprint(s.settings.Sources)
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return nil
}

func (s *Store) CreatePrompt(in Prompt) (Prompt, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Content = strings.TrimSpace(in.Content)
	if in.Title == "" || in.Content == "" {
		return Prompt{}, errors.New("title and content are required")
	}
	s.mu.Lock()
	sourceRoot := strings.TrimSpace(in.Source)
	if sourceRoot == "" {
		for _, src := range s.sources {
			if src.Valid {
				sourceRoot = src.Path
				break
			}
		}
		if sourceRoot == "" {
			def := filepath.Join(s.dir, "prompts")
			if err := os.MkdirAll(def, 0o755); err != nil {
				s.mu.Unlock()
				return Prompt{}, err
			}
			s.settings.Sources = append(s.settings.Sources, def)
			_ = s.saveConfigLocked()
			sourceRoot = def
		}
	} else if !slices.Contains(s.settings.Sources, sourceRoot) {
		s.mu.Unlock()
		return Prompt{}, errors.New("source folder is not mounted")
	}
	baseName := strings.TrimSpace(in.Slug)
	if baseName == "" {
		baseName = in.Title
	}
	filePath, slug, err := uniqueMarkdownPath(sourceRoot, strings.TrimSpace(in.Folder), baseName)
	if err != nil {
		s.mu.Unlock()
		return Prompt{}, err
	}
	if !safeTarget(sourceRoot, filePath) {
		s.mu.Unlock()
		return Prompt{}, errors.New("invalid target path")
	}
	raw := formatMarkdownFile(slug, in.Title, in.Description, in.Tags, in.Content)
	if err := writeFileAtomic(filePath, raw); err != nil {
		s.mu.Unlock()
		return Prompt{}, err
	}
	s.rescanLocked()
	s.fingerprint = sourceFingerprint(s.settings.Sources)
	id := promptID(filePath)
	var created Prompt
	for _, p := range s.prompts {
		if p.ID == id {
			created = clonePrompt(p)
			break
		}
	}
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return created, nil
}

func (s *Store) UpdatePrompt(id string, in Prompt) (Prompt, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Content = strings.TrimSpace(in.Content)
	if in.Title == "" || in.Content == "" {
		return Prompt{}, errors.New("title and content are required")
	}
	s.mu.Lock()
	idx := slices.IndexFunc(s.prompts, func(p Prompt) bool { return p.ID == id })
	if idx < 0 {
		s.mu.Unlock()
		return Prompt{}, os.ErrNotExist
	}
	cur := s.prompts[idx]
	targetRoot := cur.Source
	if reqSrc := strings.TrimSpace(in.Source); reqSrc != "" && reqSrc != cur.Source {
		if !slices.Contains(s.settings.Sources, reqSrc) {
			s.mu.Unlock()
			return Prompt{}, errors.New("source folder is not mounted")
		}
		targetRoot = reqSrc
	}
	targetPath := cur.FilePath
	targetSlug := cur.Slug
	moving := targetRoot != cur.Source
	if moving {
		var err error
		targetPath, targetSlug, err = uniqueMarkdownPath(targetRoot, cur.Folder, cur.Slug)
		if err != nil {
			s.mu.Unlock()
			return Prompt{}, err
		}
	}
	if !safeTarget(targetRoot, targetPath) {
		s.mu.Unlock()
		return Prompt{}, errors.New("invalid target path")
	}
	raw := formatMarkdownFile(targetSlug, in.Title, in.Description, in.Tags, in.Content)
	if err := writeFileAtomic(targetPath, raw); err != nil {
		s.mu.Unlock()
		return Prompt{}, err
	}
	if moving && targetPath != cur.FilePath && safeTarget(cur.Source, cur.FilePath) {
		_ = os.Remove(cur.FilePath)
		if u := s.usage[cur.ID]; u > 0 {
			s.usage[promptID(targetPath)] = u
			delete(s.usage, cur.ID)
			_ = s.saveUsageLocked()
		}
	}
	s.rescanLocked()
	s.fingerprint = sourceFingerprint(s.settings.Sources)
	newID := promptID(targetPath)
	var updated Prompt
	for _, p := range s.prompts {
		if p.ID == newID {
			updated = clonePrompt(p)
			break
		}
	}
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return updated, nil
}

func (s *Store) DeletePrompt(id string) error {
	s.mu.Lock()
	idx := slices.IndexFunc(s.prompts, func(p Prompt) bool { return p.ID == id })
	if idx < 0 {
		s.mu.Unlock()
		return os.ErrNotExist
	}
	cur := s.prompts[idx]
	if !slices.Contains(s.settings.Sources, cur.Source) || !safeTarget(cur.Source, cur.FilePath) {
		s.mu.Unlock()
		return errors.New("refusing to delete file outside mounted source")
	}
	if err := os.Remove(cur.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.mu.Unlock()
		return err
	}
	delete(s.usage, cur.ID)
	_ = s.saveUsageLocked()
	s.rescanLocked()
	s.fingerprint = sourceFingerprint(s.settings.Sources)
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return nil
}

func (s *Store) UsePrompt(id string, vars map[string]string) (string, error) {
	s.mu.Lock()
	idx := slices.IndexFunc(s.prompts, func(p Prompt) bool { return p.ID == id })
	if idx < 0 {
		s.mu.Unlock()
		return "", os.ErrNotExist
	}
	s.prompts[idx].UsageCount++
	s.usage[id] = s.prompts[idx].UsageCount
	content := Render(s.prompts[idx].Content, vars)
	s.dirtyUsage = true
	if s.timer != nil {
		s.timer.Reset(2 * time.Second)
	} else {
		s.timer = time.AfterFunc(2*time.Second, func() {
			s.mu.Lock()
			if s.dirtyUsage {
				s.dirtyUsage = false
				_ = s.saveUsageLocked()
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

func (s *Store) UpdateSettings(in Settings) (Settings, error) {
	s.mu.Lock()
	next := s.settings
	next.Shortcut = NormalizeShortcut(in.Shortcut)
	next.ShortcutEnabled = in.ShortcutEnabled
	next.AutoPaste = in.AutoPaste
	next.StartAtLogin = in.StartAtLogin
	if in.Theme == "light" || in.Theme == "dark" || in.Theme == "system" {
		next.Theme = in.Theme
	}
	if in.Sources != nil {
		next.Sources = in.Sources
	}
	s.settings = next
	s.normalizeSettings()
	if err := s.saveConfigLocked(); err != nil {
		s.mu.Unlock()
		return Settings{}, err
	}
	if in.Sources != nil {
		s.rescanLocked()
		s.fingerprint = sourceFingerprint(s.settings.Sources)
	}
	saved := s.cloneSettingsLocked()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return saved, nil
}

func (s *Store) normalizeSettings() {
	if s.settings.Theme != "light" && s.settings.Theme != "dark" && s.settings.Theme != "system" {
		s.settings.Theme = "system"
	}
	if s.settings.Shortcut == "" && s.settings.ShortcutEnabled {
		s.settings.Shortcut = DefaultSettings().Shortcut
	} else {
		s.settings.Shortcut = NormalizeShortcut(s.settings.Shortcut)
	}
	clean := make([]string, 0, len(s.settings.Sources))
	for _, raw := range s.settings.Sources {
		if abs, err := expandSourcePath(raw); err == nil && !slices.Contains(clean, abs) {
			clean = append(clean, abs)
		}
	}
	s.settings.Sources = clean
}

func (s *Store) rescanLocked() {
	names := sourceDisplayNames(s.settings.Sources)
	sources := make([]Source, 0, len(s.settings.Sources))
	prompts := make([]Prompt, 0, 64)
	seen := map[string]bool{}
	for _, root := range s.settings.Sources {
		items, ok := scanSource(root, s.usage)
		count := 0
		for _, p := range items {
			if seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			prompts = append(prompts, p)
			count++
		}
		sources = append(sources, Source{Path: root, Name: names[root], Count: count, Valid: ok})
	}
	slices.SortFunc(prompts, func(a, b Prompt) int {
		if a.UsageCount != b.UsageCount {
			return b.UsageCount - a.UsageCount
		}
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Slug, b.Slug)
	})
	s.sources = sources
	s.prompts = prompts
	s.index = make([]indexedPrompt, len(prompts))
	for i, p := range prompts {
		s.index[i] = buildIndex(p)
	}
}

func (s *Store) saveConfigLocked() error {
	raw, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.configPath, raw)
}

func (s *Store) saveUsageLocked() error {
	raw, err := json.MarshalIndent(s.usage, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.usagePath, raw)
}
