package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	maxMarkdownBytes = 256 << 10
	maxScanDepth     = 8
	maxScanFiles     = 5000
)

type fmMode uint8

const (
	fmNone fmMode = iota
	fmTags
	fmDescBlock
	fmExtraBlock
)

type parsedDoc struct {
	title       string
	description string
	tags        []string
	extraFM     []string
	body        string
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
	doc := parsedDoc{body: body}
	mode := fmNone
	var blockLines []string
	flushBlock := func() {
		if mode == fmDescBlock && len(blockLines) > 0 {
			for len(blockLines) > 0 && blockLines[len(blockLines)-1] == "" {
				blockLines = blockLines[:len(blockLines)-1]
			}
			doc.description = strings.Join(blockLines, "\n")
			blockLines = nil
		}
		mode = fmNone
	}
	for _, line := range strings.Split(header, "\n") {
		if mode == fmDescBlock {
			if strings.TrimSpace(line) == "" {
				blockLines = append(blockLines, "")
				continue
			}
			if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
				blockLines = append(blockLines, strings.TrimSpace(line))
				continue
			}
			flushBlock()
		}
		if mode == fmExtraBlock {
			if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.TrimSpace(line) == "" {
				doc.extraFM = append(doc.extraFM, line)
				continue
			}
			mode = fmNone
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if mode == fmTags && strings.HasPrefix(trimmed, "- ") {
			if val := unquoteYAML(strings.TrimSpace(trimmed[2:])); val != "" {
				doc.tags = append(doc.tags, val)
			}
			continue
		}
		mode = fmNone
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			doc.extraFM = append(doc.extraFM, line)
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		switch key {
		case "title":
			doc.title = unquoteYAML(val)
		case "description":
			if val == "|" || val == ">" || val == "|-" || val == ">-" {
				mode = fmDescBlock
				blockLines = nil
			} else {
				doc.description = unquoteYAML(val)
			}
		case "tags":
			if val == "" {
				mode = fmTags
			} else if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
				for _, item := range splitYAMLInlineList(val[1 : len(val)-1]) {
					if t := unquoteYAML(strings.TrimSpace(item)); t != "" {
						doc.tags = append(doc.tags, t)
					}
				}
			} else if t := unquoteYAML(val); t != "" {
				doc.tags = append(doc.tags, t)
			}
		default:
			doc.extraFM = append(doc.extraFM, line)
			if val == "" || val == "|" || val == ">" || val == "|-" || val == ">-" {
				mode = fmExtraBlock
			}
		}
	}
	flushBlock()
	return doc
}

func splitYAMLInlineList(s string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			cur.WriteByte(c)
			escaped = false
			continue
		}
		if quote == '"' && c == '\\' {
			cur.WriteByte(c)
			escaped = true
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			cur.WriteByte(c)
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			cur.WriteByte(c)
			continue
		}
		if c == ',' {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func formatMarkdownFile(slug, title, description string, tags []string, content string, extraFM []string) []byte {
	title = strings.TrimSpace(title)
	description = strings.TrimSpace(description)
	tags = cleanTags(tags)
	body := strings.TrimSpace(strings.ReplaceAll(content, "\r\n", "\n"))
	bodyHasLeadingRule := body == "---" || strings.HasPrefix(body, "---\n")
	needFM := (title != "" && title != slug) || description != "" || len(tags) > 0 || len(extraFM) > 0 || bodyHasLeadingRule
	var b strings.Builder
	if needFM {
		b.WriteString("---\n")
		if title != "" && (title != slug || (description == "" && len(tags) == 0 && len(extraFM) == 0)) {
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
		for _, line := range extraFM {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		b.WriteString("---\n\n")
	}
	b.WriteString(body)
	b.WriteByte('\n')
	return []byte(b.String())
}

func unquoteYAML(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		inner := s[1 : len(s)-1]
		var b strings.Builder
		b.Grow(len(inner))
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) {
				i++
				switch inner[i] {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				case '"':
					b.WriteByte('"')
				case '\\':
					b.WriteByte('\\')
				default:
					b.WriteByte(inner[i])
				}
				continue
			}
			b.WriteByte(inner[i])
		}
		return b.String()
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func quoteYAML(s string) string {
	needsQuote := strings.ContainsAny(s, ":#[]{}\",'&*!|>%@`\n\r\t") || strings.TrimSpace(s) != s
	if !needsQuote {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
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
	return filepath.Abs(filepath.Clean(p))
}

func isBundlePath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".app", ".bundle", ".pkg", ".framework", ".plugin", ".prefpane", ".kext":
		return true
	default:
		return false
	}
}

func isBlockedSourceDir(abs string) bool {
	if isBlockedCleanDir(filepath.Clean(abs)) {
		return true
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		if isBlockedCleanDir(filepath.Clean(real)) {
			return true
		}
	}
	return false
}

func normPathCase(p string) string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

func isBlockedCleanDir(clean string) bool {
	if isBundlePath(clean) {
		return true
	}
	if filepath.Dir(clean) == clean {
		return true
	}
	cmp := normPathCase(clean)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		h := normPathCase(filepath.Clean(home))
		if cmp == h {
			return true
		}
		for _, sens := range []string{".ssh", ".gnupg", ".aws", ".kube"} {
			sdir := normPathCase(filepath.Join(filepath.Clean(home), sens))
			if cmp == sdir || withinDir(sdir, cmp) {
				return true
			}
		}
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if cmp == "/var" || cmp == "/private/var" {
			return true
		}
		for _, sys := range []string{"/etc", "/private/etc", "/System", "/Library", "/usr", "/bin", "/sbin", "/dev", "/proc", "/sys"} {
			sc := normPathCase(sys)
			if cmp == sc || withinDir(sc, cmp) {
				return true
			}
		}
	}
	return false
}

func withinDir(root, target string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func walkSourceMarkdown(root string, fn func(absPath string, fi fs.FileInfo)) bool {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return false
	}
	walkRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	count := 0
	_ = filepath.WalkDir(walkRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if path != walkRoot && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != walkRoot && name == "node_modules" {
				return filepath.SkipDir
			}
			if rel, rerr := filepath.Rel(walkRoot, path); rerr == nil && rel != "." {
				if strings.Count(filepath.ToSlash(rel), "/")+1 > maxScanDepth {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(name), ".md") {
			return nil
		}
		if count >= maxScanFiles {
			return filepath.SkipAll
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, rerr := filepath.Rel(walkRoot, path)
		if rerr != nil || strings.HasPrefix(rel, "..") {
			return nil
		}
		count++
		fn(filepath.Join(root, rel), fi)
		return nil
	})
	return true
}

func scanSource(root string, usage map[string]int) ([]Prompt, bool) {
	var out []Prompt
	ok := walkSourceMarkdown(root, func(absPath string, fi fs.FileInfo) {
		if p, parsed := parseMarkdownFile(absPath, root, fi, usage[promptID(absPath)]); parsed {
			out = append(out, p)
		}
	})
	return out, ok
}

func sourceFingerprint(sources []string) string {
	var entries []string
	for _, root := range sources {
		ok := walkSourceMarkdown(root, func(absPath string, fi fs.FileInfo) {
			entries = append(entries, absPath+"|"+fi.ModTime().UTC().Format(time.RFC3339Nano)+"|"+strconv.FormatInt(fi.Size(), 10))
		})
		if !ok {
			entries = append(entries, root+":missing")
		}
	}
	slices.Sort(entries)
	sum := sha256.Sum256([]byte(strings.Join(entries, "\n")))
	return hex.EncodeToString(sum[:])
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
			out[p] = filepath.Base(filepath.Dir(p)) + "/" + base
		} else {
			out[p] = base
		}
	}
	return out
}

func uniqueMarkdownPath(root, folder, baseSlug string) (string, string, error) {
	dir := root
	if folder != "" {
		if filepath.IsAbs(folder) {
			return "", "", errors.New("invalid folder path")
		}
		for _, seg := range strings.Split(filepath.ToSlash(folder), "/") {
			if seg == "" || strings.HasPrefix(seg, ".") || seg == "node_modules" {
				return "", "", errors.New("invalid folder path")
			}
		}
		dir = filepath.Join(root, filepath.FromSlash(folder))
		if !withinDir(root, dir) {
			return "", "", errors.New("invalid folder path")
		}
	}
	slug := slugify(baseSlug)
	candidate := filepath.Join(dir, slug+".md")
	if !withinDir(root, candidate) {
		return "", "", errors.New("invalid file path")
	}
	if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate, slug, nil
	}
	for n := 2; n < 1000; n++ {
		nextSlug := slug + "-" + strconv.Itoa(n)
		candidate = filepath.Join(dir, nextSlug+".md")
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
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
	low := strings.ToLower(strings.TrimSpace(name))
	return low == "clipboard" || low == "date"
}

func placeholderAt(content string, start int) (string, int, bool) {
	if content[start] != '{' {
		return "", 0, false
	}
	end := strings.IndexByte(content[start+1:], '}')
	if end < 0 {
		return "", -1, false
	}
	raw := content[start+1 : start+1+end]
	if strings.ContainsAny(raw, "{\r\n") {
		return "", 0, false
	}
	return strings.TrimSpace(raw), start + end + 1, true
}

func HasDynamicVar(content, target string) bool {
	want := strings.ToLower(strings.TrimSpace(target))
	for i := 0; i < len(content); i++ {
		name, end, ok := placeholderAt(content, i)
		if end < 0 {
			break
		}
		if ok {
			if strings.ToLower(name) == want {
				return true
			}
			i = end
		}
	}
	return false
}

func ExtractVariables(content string) []string {
	vars := []string{}
	for i := 0; i < len(content); i++ {
		name, end, ok := placeholderAt(content, i)
		if end < 0 {
			break
		}
		if ok {
			if name != "" && !isDynamicVar(name) && !slices.Contains(vars, name) {
				vars = append(vars, name)
			}
			i = end
		}
	}
	return vars
}

func Render(content string, vars map[string]string) string {
	var b strings.Builder
	b.Grow(len(content))
	for i := 0; i < len(content); i++ {
		if key, end, ok := placeholderAt(content, i); ok {
			if val, exists := vars[key]; exists && val != "" {
				b.WriteString(val)
				i = end
				continue
			}
			switch strings.ToLower(key) {
			case "clipboard":
				if val := vars["clipboard"]; val != "" {
					b.WriteString(val)
					i = end
					continue
				}
			case "date":
				b.WriteString(time.Now().Format("2006-01-02"))
				i = end
				continue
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
	if !withinDir(root, target) || !strings.EqualFold(filepath.Ext(target), ".md") {
		return false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	cur := filepath.Clean(root)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, seg := range parts {
		if seg == "" || strings.HasPrefix(seg, ".") || seg == "node_modules" {
			return false
		}
		cur = filepath.Join(cur, seg)
		if fi, err := os.Lstat(cur); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				return false
			}
			if i == len(parts)-1 && fi.IsDir() {
				return false
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	parent := filepath.Dir(target)
	for curDir := parent; ; {
		if realCur, err := filepath.EvalSymlinks(curDir); err == nil {
			if realCur != realRoot && !withinDir(realRoot, realCur) {
				return false
			}
			break
		}
		next := filepath.Dir(curDir)
		if next == curDir {
			return false
		}
		curDir = next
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
