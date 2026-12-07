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

var ErrClosed = errors.New("store is closed")

type Theme string

const (
	ThemeSystem Theme = "system"
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

func (t Theme) valid() bool {
	return t == ThemeSystem || t == ThemeLight || t == ThemeDark
}

type PromptInput struct {
	Slug        string   `json:"slug,omitempty"`
	Title       string   `json:"title"`
	Content     string   `json:"content"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags"`
	Source      string   `json:"source,omitempty"`
	Folder      string   `json:"folder,omitempty"`
}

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

type Preferences struct {
	Shortcut        string `json:"shortcut"`
	ShortcutEnabled bool   `json:"shortcutEnabled"`
	AutoPaste       bool   `json:"autoPaste"`
	Theme           Theme  `json:"theme"`
	StartAtLogin    bool   `json:"startAtLogin"`
}

type Settings struct {
	Sources []string `json:"sources"`
	Preferences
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
	closed      bool
	timer       *time.Timer
	onChange    func()
	stopCh      chan struct{}
	watchDone   chan struct{}
	closeOnce   sync.Once
}

func DefaultSettings() Settings {
	return Settings{
		Preferences: Preferences{
			Shortcut:        "CmdOrCtrl+Shift+P",
			ShortcutEnabled: true,
			AutoPaste:       runtime.GOOS == "darwin",
			Theme:           ThemeSystem,
		},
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
		watchDone:  make(chan struct{}),
	}
	if raw, err := os.ReadFile(s.usagePath); err == nil {
		_ = json.Unmarshal(raw, &s.usage)
		if s.usage == nil {
			s.usage = map[string]int{}
		}
		for k, v := range s.usage {
			if v <= 0 {
				delete(s.usage, k)
			}
		}
	}
	if raw, err := os.ReadFile(s.configPath); err == nil {
		if err := json.Unmarshal(raw, &s.settings); err != nil {
			if berr := writeFileAtomic(s.configPath+".corrupt", raw); berr != nil {
				return nil, berr
			}
			s.settings = DefaultSettings()
			s.bootstrapFirstRun(isolated)
			if err := s.saveConfigLocked(); err != nil {
				return nil, err
			}
		} else {
			s.settings = normalizedSettings(s.settings)
		}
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
	if len(s.settings.Sources) == 0 {
		def := filepath.Join(s.dir, "prompts")
		_ = os.MkdirAll(def, 0o755)
		s.settings.Sources = []string{def}
	}
	s.settings = normalizedSettings(s.settings)
}

func (s *Store) watchLoop() {
	defer close(s.watchDone)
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
			if s.closed || !slices.Equal(srcs, s.settings.Sources) || s.fingerprint != prevFP {
				s.mu.Unlock()
				continue
			}
			s.rescanLocked()
			s.fingerprint = nextFP
			cb := s.onChange
			s.mu.Unlock()
			notify(cb)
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
	<-s.watchDone
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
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

func notify(cb func()) {
	if cb != nil {
		go cb()
	}
}

func (s *Store) refreshLocked() func() {
	s.rescanLocked()
	s.fingerprint = sourceFingerprint(s.settings.Sources)
	return s.onChange
}

func (s *Store) findPromptLocked(id string) Prompt {
	for _, p := range s.prompts {
		if p.ID == id {
			return clonePrompt(p)
		}
	}
	return Prompt{}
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
		return comparePrompts(&s.prompts[a.idx], &s.prompts[b.idx], true)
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
	if isBlockedSourceDir(abs) {
		return Source{}, errors.New("folder cannot be a system, home, bundle, or sensitive directory")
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
	if s.closed {
		s.mu.Unlock()
		return Source{}, ErrClosed
	}
	next := s.cloneSettingsLocked()
	if !slices.Contains(next.Sources, abs) {
		next.Sources = append(next.Sources, abs)
	}
	next = normalizedSettings(next)
	if err := writeJSONAtomic(s.configPath, next); err != nil {
		s.mu.Unlock()
		return Source{}, err
	}
	s.settings = next
	cb := s.refreshLocked()
	var found Source
	for _, src := range s.sources {
		if src.Path == abs {
			found = src
			break
		}
	}
	s.mu.Unlock()
	notify(cb)
	return found, nil
}

func (s *Store) RemoveSource(rawPath string) error {
	abs, err := expandSourcePath(rawPath)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	next := s.cloneSettingsLocked()
	idx := slices.Index(next.Sources, abs)
	if idx < 0 {
		idx = slices.Index(next.Sources, strings.TrimSpace(rawPath))
	}
	if idx < 0 {
		s.mu.Unlock()
		return os.ErrNotExist
	}
	next.Sources = slices.Delete(next.Sources, idx, idx+1)
	if err := writeJSONAtomic(s.configPath, next); err != nil {
		s.mu.Unlock()
		return err
	}
	s.settings = next
	cb := s.refreshLocked()
	s.mu.Unlock()
	notify(cb)
	return nil
}

func (s *Store) CreatePrompt(in PromptInput) (Prompt, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Content = strings.TrimSpace(in.Content)
	if in.Title == "" || in.Content == "" {
		return Prompt{}, errors.New("title and content are required")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Prompt{}, ErrClosed
	}
	sourceRoot := strings.TrimSpace(in.Source)
	useDefault := false
	autoMount := false
	if sourceRoot == "" {
		for _, src := range s.sources {
			if src.Valid {
				sourceRoot = src.Path
				break
			}
		}
		if sourceRoot == "" {
			sourceRoot = filepath.Join(s.dir, "prompts")
			useDefault = true
			autoMount = !slices.Contains(s.settings.Sources, sourceRoot)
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
	raw := formatMarkdownFile(slug, in.Title, in.Description, in.Tags, in.Content, nil)
	if len(raw) > maxMarkdownBytes {
		s.mu.Unlock()
		return Prompt{}, errors.New("prompt exceeds 256 KiB limit")
	}
	if useDefault {
		if err := os.MkdirAll(sourceRoot, 0o755); err != nil {
			s.mu.Unlock()
			return Prompt{}, err
		}
	}
	var nextCfg Settings
	if autoMount {
		nextCfg = s.cloneSettingsLocked()
		nextCfg.Sources = append(nextCfg.Sources, sourceRoot)
		nextCfg = normalizedSettings(nextCfg)
	}
	if !safeTarget(sourceRoot, filePath) {
		s.mu.Unlock()
		return Prompt{}, errors.New("invalid target path")
	}
	if autoMount {
		if err := writeJSONAtomic(s.configPath, nextCfg); err != nil {
			s.mu.Unlock()
			return Prompt{}, err
		}
	}
	if err := writeFileAtomic(filePath, raw); err != nil {
		if autoMount {
			_ = s.saveConfigLocked()
		}
		s.mu.Unlock()
		return Prompt{}, err
	}
	if autoMount {
		s.settings = nextCfg
	}
	cb := s.refreshLocked()
	created := s.findPromptLocked(promptID(filePath))
	s.mu.Unlock()
	notify(cb)
	return created, nil
}

func (s *Store) UpdatePrompt(id string, in PromptInput) (Prompt, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Content = strings.TrimSpace(in.Content)
	if in.Title == "" || in.Content == "" {
		return Prompt{}, errors.New("title and content are required")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Prompt{}, ErrClosed
	}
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
	var extraFM []string
	if prevRaw, err := os.ReadFile(cur.FilePath); err == nil {
		extraFM = parseFrontmatter(string(prevRaw)).extraFM
	}
	raw := formatMarkdownFile(targetSlug, in.Title, in.Description, in.Tags, in.Content, extraFM)
	if len(raw) > maxMarkdownBytes {
		s.mu.Unlock()
		return Prompt{}, errors.New("prompt exceeds 256 KiB limit")
	}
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
	cb := s.refreshLocked()
	updated := s.findPromptLocked(promptID(targetPath))
	s.mu.Unlock()
	notify(cb)
	return updated, nil
}

func (s *Store) DeletePrompt(id string) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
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
	cb := s.refreshLocked()
	s.mu.Unlock()
	notify(cb)
	return nil
}

func (s *Store) UsePrompt(id string, vars map[string]string) (string, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", ErrClosed
	}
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
			if !s.closed && s.dirtyUsage {
				s.dirtyUsage = false
				_ = s.saveUsageLocked()
			}
			s.mu.Unlock()
		})
	}
	cb := s.onChange
	s.mu.Unlock()
	notify(cb)
	return content, nil
}

func (s *Store) UpdateSettings(in Preferences) (Settings, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Settings{}, ErrClosed
	}
	next := s.cloneSettingsLocked()
	next.Shortcut = NormalizeShortcut(in.Shortcut)
	next.ShortcutEnabled = in.ShortcutEnabled
	next.AutoPaste = in.AutoPaste
	next.StartAtLogin = in.StartAtLogin
	if in.Theme.valid() {
		next.Theme = in.Theme
	}
	next = normalizedSettings(next)
	if err := writeJSONAtomic(s.configPath, next); err != nil {
		s.mu.Unlock()
		return Settings{}, err
	}
	s.settings = next
	saved := s.cloneSettingsLocked()
	cb := s.onChange
	s.mu.Unlock()
	notify(cb)
	return saved, nil
}

func normalizedSettings(in Settings) Settings {
	if !in.Theme.valid() {
		in.Theme = ThemeSystem
	}
	if in.Shortcut == "" && in.ShortcutEnabled {
		in.Shortcut = DefaultSettings().Shortcut
	} else {
		in.Shortcut = NormalizeShortcut(in.Shortcut)
	}
	clean := make([]string, 0, len(in.Sources))
	for _, raw := range in.Sources {
		if abs, err := expandSourcePath(raw); err == nil && !isBlockedSourceDir(abs) && !slices.Contains(clean, abs) {
			clean = append(clean, abs)
		}
	}
	in.Sources = clean
	return in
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
		return comparePrompts(&a, &b, false)
	})
	s.sources = sources
	s.prompts = prompts
	s.index = make([]indexedPrompt, len(prompts))
	for i, p := range prompts {
		s.index[i] = buildIndex(p)
	}
}

func comparePrompts(a, b *Prompt, byTitle bool) int {
	if a.UsageCount != b.UsageCount {
		return b.UsageCount - a.UsageCount
	}
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		return 1
	}
	if byTitle {
		return strings.Compare(a.Title, b.Title)
	}
	return strings.Compare(a.Slug, b.Slug)
}

func (s *Store) saveConfigLocked() error { return writeJSONAtomic(s.configPath, s.settings) }
func (s *Store) saveUsageLocked() error  { return writeJSONAtomic(s.usagePath, s.usage) }

func writeJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, raw)
}
