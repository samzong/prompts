package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

const maxMarkdownBytes = 256 << 10

type parsedDoc struct {
	title       string
	description string
	tags        []string
	body        string
	hasFM       bool
}

func parseMarkdownFile(path, sourceRoot string, info fs.FileInfo, usage int) (Prompt, bool) {
	if info.Size() > maxMarkdownBytes {
		return Prompt{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Prompt{}, false
	}
	rel, err := filepath.Rel(sourceRoot, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return Prompt{}, false
	}
	relSlash := filepath.ToSlash(rel)
	base := filepath.Base(path)
	slug := strings.TrimSuffix(base, filepath.Ext(base))
	folder := filepath.ToSlash(filepath.Dir(rel))
	if folder == "." {
		folder = ""
	}
	doc := parseFrontmatter(string(raw))
	title := strings.TrimSpace(doc.title)
	if title == "" {
		title = slug
	}
	content := strings.TrimSpace(doc.body)
	if content == "" {
		return Prompt{}, false
	}
	return Prompt{
		ID:          promptID(path),
		Slug:        slug,
		Title:       title,
		Content:     content,
		Description: strings.TrimSpace(doc.description),
		Variables:   ExtractVariables(content),
		Tags:        cleanTags(doc.tags),
		Source:      sourceRoot,
		Folder:      folder,
		RelPath:     relSlash,
		FilePath:    path,
		UpdatedAt:   info.ModTime().UTC(),
		UsageCount:  usage,
	}, true
}

func parseFrontmatter(raw string) parsedDoc {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return parsedDoc{body: text}
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---\n")
	sepLen := 5
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			end = len(rest) - 4
			sepLen = 4
		} else {
			return parsedDoc{body: text}
		}
	}
	header := rest[:end]
	body := strings.TrimLeft(rest[end+sepLen:], "\n")
	doc := parsedDoc{body: body, hasFM: true}
	inTags := false
	for _, line := range strings.Split(header, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if inTags && strings.HasPrefix(trimmed, "- ") {
			val := unquoteYAML(strings.TrimSpace(trimmed[2:]))
			if val != "" {
				doc.tags = append(doc.tags, val)
			}
			continue
		}
		inTags = false
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		switch key {
		case "title":
			doc.title = unquoteYAML(val)
		case "description":
			doc.description = unquoteYAML(val)
		case "tags":
			if val == "" {
				inTags = true
			} else if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
				for _, item := range strings.Split(val[1:len(val)-1], ",") {
					if t := unquoteYAML(strings.TrimSpace(item)); t != "" {
						doc.tags = append(doc.tags, t)
					}
				}
			} else if t := unquoteYAML(val); t != "" {
				doc.tags = append(doc.tags, t)
			}
		}
	}
	return doc
}

func formatMarkdownFile(slug, title, description string, tags []string, content string) []byte {
	title = strings.TrimSpace(title)
	description = strings.TrimSpace(description)
	tags = cleanTags(tags)
	body := strings.TrimSpace(strings.ReplaceAll(content, "\r\n", "\n"))
	needFM := (title != "" && title != slug) || description != "" || len(tags) > 0
	var b strings.Builder
	if needFM {
		b.WriteString("---\n")
		if title != "" && title != slug {
			b.WriteString("title: ")
			b.WriteString(quoteYAML(title))
			b.WriteByte('\n')
		}
		if description != "" {
			b.WriteString("description: ")
			b.WriteString(quoteYAML(description))
			b.WriteByte('\n')
		}
		if len(tags) > 0 {
			b.WriteString("tags: [")
			for i, t := range tags {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(quoteYAML(t))
			}
			b.WriteString("]\n")
		}
		b.WriteString("---\n\n")
	}
	b.WriteString(body)
	b.WriteByte('\n')
	return []byte(b.String())
}

func unquoteYAML(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		inner := s[1 : len(s)-1]
		if s[0] == '"' {
			inner = strings.ReplaceAll(inner, `\"`, `"`)
			inner = strings.ReplaceAll(inner, `\\`, `\`)
		}
		return inner
	}
	return s
}

func quoteYAML(s string) string {
	needsQuote := strings.ContainsAny(s, ":#[]{}\",'&*!|>%@`") || strings.TrimSpace(s) != s
	if !needsQuote {
		return s
	}
	esc := strings.ReplaceAll(s, `\`, `\\`)
	esc = strings.ReplaceAll(esc, `"`, `\"`)
	return `"` + esc + `"`
}

func promptID(absPath string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(absPath)))
	return hex.EncodeToString(sum[:8])
}

func slugify(raw string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || unicode.IsSpace(r) || r == '/':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "prompt"
	}
	return out
}

func expandSourcePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("folder path is required")
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", errors.New("cannot resolve home directory")
		}
		if p == "~" {
			p = home
		} else {
			p = filepath.Join(home, p[2:])
		}
	}
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return "", err
	}
	return abs, nil
}

func withinDir(root, target string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func scanSource(root string, usage map[string]int) ([]Prompt, bool) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, false
	}
	var out []Prompt
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if path != root && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != root && name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(name), ".md") {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		if p, ok := parseMarkdownFile(path, root, fi, usage[promptID(path)]); ok {
			out = append(out, p)
		}
		return nil
	})
	return out, true
}

func sourceFingerprint(sources []string) string {
	var entries []string
	for _, root := range sources {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			entries = append(entries, root+":missing")
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if path != root && strings.HasPrefix(name, ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if path != root && name == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.EqualFold(filepath.Ext(name), ".md") {
				return nil
			}
			if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
				entries = append(entries, path+"|"+fi.ModTime().UTC().Format(time.RFC3339Nano)+"|"+hexSize(fi.Size()))
			}
			return nil
		})
	}
	slices.Sort(entries)
	sum := sha256.Sum256([]byte(strings.Join(entries, "\n")))
	return hex.EncodeToString(sum[:])
}

func hexSize(n int64) string {
	var buf [20]byte
	i := len(buf)
	if n == 0 {
		return "0"
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func sourceDisplayNames(paths []string) map[string]string {
	counts := map[string]int{}
	for _, p := range paths {
		counts[filepath.Base(p)]++
	}
	out := make(map[string]string, len(paths))
	for _, p := range paths {
		base := filepath.Base(p)
		if counts[base] > 1 {
			parent := filepath.Base(filepath.Dir(p))
			out[p] = parent + "/" + base
		} else {
			out[p] = base
		}
	}
	return out
}

func uniqueMarkdownPath(root, folder, baseSlug string) (string, string, error) {
	dir := root
	if folder != "" {
		clean := filepath.Clean(filepath.FromSlash(folder))
		dir = filepath.Join(root, clean)
		if !withinDir(root, dir) {
			return "", "", errors.New("invalid folder path")
		}
	}
	slug := slugify(baseSlug)
	candidate := filepath.Join(dir, slug+".md")
	if !withinDir(root, candidate) {
		return "", "", errors.New("invalid file path")
	}
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate, slug, nil
	}
	for n := 2; n < 1000; n++ {
		nextSlug := slug + "-" + hexSize(int64(n))
		candidate = filepath.Join(dir, nextSlug+".md")
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nextSlug, nil
		}
	}
	return "", "", errors.New("could not allocate unique filename")
}

func writeFileAtomic(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".prompts-*.tmp")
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
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

func isDynamicVar(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "clipboard", "date":
		return true
	default:
		return false
	}
}

func HasDynamicVar(content, target string) bool {
	want := strings.ToLower(strings.TrimSpace(target))
	for i := 0; i < len(content); i++ {
		if content[i] != '{' {
			continue
		}
		end := strings.IndexByte(content[i+1:], '}')
		if end < 0 {
			break
		}
		raw := content[i+1 : i+1+end]
		if !strings.ContainsAny(raw, "{\r\n") && strings.ToLower(strings.TrimSpace(raw)) == want {
			return true
		}
		i += end + 1
	}
	return false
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
		if name := strings.TrimSpace(raw); name != "" && !isDynamicVar(name) && !slices.Contains(vars, name) {
			vars = append(vars, name)
		}
		i += end + 1
	}
	return vars
}

func Render(content string, vars map[string]string) string {
	var b strings.Builder
	b.Grow(len(content))
	for i := 0; i < len(content); i++ {
		if content[i] == '{' {
			if end := strings.IndexByte(content[i+1:], '}'); end >= 0 {
				raw := content[i+1 : i+1+end]
				if !strings.ContainsAny(raw, "{\r\n") {
					key := strings.TrimSpace(raw)
					if val, ok := vars[key]; ok && val != "" {
						b.WriteString(val)
						i += end + 1
						continue
					}
					low := strings.ToLower(key)
					if low == "clipboard" {
						if val, ok := vars["clipboard"]; ok && val != "" {
							b.WriteString(val)
							i += end + 1
							continue
						}
					} else if low == "date" {
						b.WriteString(time.Now().Format("2006-01-02"))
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

func buildIndex(p Prompt) indexedPrompt {
	slug, title, content, desc := strings.ToLower(p.Slug), strings.ToLower(p.Title), strings.ToLower(p.Content), strings.ToLower(p.Description)
	tags := make([]string, len(p.Tags))
	for i, t := range p.Tags {
		tags[i] = strings.ToLower(t)
	}
	var b strings.Builder
	b.Grow(len(slug) + len(title) + len(desc) + len(content) + len(tags)*12 + 5)
	b.WriteString(slug)
	b.WriteByte(0)
	b.WriteString(title)
	b.WriteByte(0)
	b.WriteString(desc)
	for _, t := range tags {
		b.WriteByte(0)
		b.WriteString(t)
	}
	b.WriteByte(0)
	b.WriteString(content)
	return indexedPrompt{haystack: b.String(), slug: slug, title: title, content: content, desc: desc, tags: tags}
}

func safeTarget(root, target string) bool {
	if !withinDir(root, target) {
		return false
	}
	if !strings.EqualFold(filepath.Ext(target), ".md") {
		return false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	cur := filepath.Dir(target)
	for {
		if realCur, err := filepath.EvalSymlinks(cur); err == nil {
			if realCur != realRoot && !withinDir(realRoot, realCur) {
				return false
			}
			break
		}
		next := filepath.Dir(cur)
		if next == cur {
			return false
		}
		cur = next
	}
	if fi, err := os.Lstat(target); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	return true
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
