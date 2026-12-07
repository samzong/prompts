package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/samzong/prompts/internal/api"
	"github.com/samzong/prompts/internal/gui"
	"github.com/samzong/prompts/internal/gui/assets"
	"github.com/samzong/prompts/internal/store"
)

var version = "0.1.9"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		st, err := store.Open("")
		if err != nil {
			return err
		}
		defer st.Close()
		return gui.Run(st, version)
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println(version)
		return nil
	case "path":
		fmt.Println(store.DefaultDir())
		return nil
	case "web":
		return runWeb(args[1:])
	case "ls", "list":
		return runList(args[1:])
	case "search":
		return runSearch(args[1:])
	case "copy":
		return runCopy(args[1:])
	case "add":
		return runAdd(args[1:])
	case "help", "-h", "--help":
		printHelp()
		return nil
	default:
		printHelp()
		return fmt.Errorf("unknown command: %s", args[0])
	}
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	var flags, pos []string
	boolFlags := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			boolFlags[f.Name] = true
		}
	})
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && !boolFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return fs.Parse(append(flags, pos...))
}

func runWeb(args []string) error {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:17321", "listen address")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	st, err := store.Open("")
	if err != nil {
		return err
	}
	defer st.Close()
	var allowed []string
	if h, _, err := net.SplitHostPort(*addr); err == nil && h != "" && h != "0.0.0.0" && h != "::" {
		allowed = append(allowed, h)
	}
	srv := &http.Server{Addr: *addr, Handler: api.New(st, nil, assets.FS, version, allowed...)}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; _ = srv.Close() }()
	fmt.Printf("Prompts web UI listening on http://%s\n", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func runList(args []string) error {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	folder := fs.String("folder", "", "folder id or name")
	tag := fs.String("tag", "", "tag filter")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	st, err := store.Open("")
	if err != nil {
		return err
	}
	defer st.Close()
	source := *folder
	if source != "" {
		for _, src := range st.Snapshot().Sources {
			if src.Path == source || strings.EqualFold(src.Name, source) {
				source = src.Path
				break
			}
		}
	}
	return printResults(st.Search("", source, *tag, 0), *asJSON)
}

func runSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	limit := fs.Int("limit", 20, "max results")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	st, err := store.Open("")
	if err != nil {
		return err
	}
	defer st.Close()
	return printResults(st.Search(strings.Join(fs.Args(), " "), "", "", *limit), *asJSON)
}

func runCopy(args []string) error {
	fs := flag.NewFlagSet("copy", flag.ContinueOnError)
	stdout := fs.Bool("stdout", false, "write to stdout")
	var pairs varList
	fs.Var(&pairs, "var", "k=v variable")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("usage: prompts copy <id-or-title> [--var k=v] [--stdout]")
	}
	st, err := store.Open("")
	if err != nil {
		return err
	}
	defer st.Close()
	target := strings.Join(fs.Args(), " ")
	p, ok := st.GetPrompt(target)
	if !ok {
		matches := st.Search(target, "", "", 1)
		if len(matches) == 0 {
			return fmt.Errorf("prompt not found: %s", target)
		}
		p = matches[0].Prompt
	}
	content, err := st.UsePrompt(p.ID, pairs.Map())
	if err != nil {
		return err
	}
	if *stdout || copyClipboardCLI(content) != nil {
		fmt.Print(content)
		return nil
	}
	fmt.Printf("Copied %q to clipboard\n", p.Title)
	return nil
}

func runAdd(args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	title := fs.String("title", "", "title")
	content := fs.String("content", "", "content")
	desc := fs.String("desc", "", "description")
	tags := fs.String("tags", "", "comma-separated tags")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	st, err := store.Open("")
	if err != nil {
		return err
	}
	defer st.Close()
	var tagSlice []string
	if *tags != "" {
		tagSlice = strings.Split(*tags, ",")
	}
	p, err := st.CreatePrompt(store.PromptInput{Title: *title, Content: *content, Description: *desc, Tags: tagSlice})
	if err != nil {
		return err
	}
	fmt.Printf("Created %s (%s)\n", p.Title, p.ID)
	return nil
}

func printResults(items []store.SearchResult, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	}
	for _, item := range items {
		tags := ""
		if len(item.Tags) > 0 {
			tags = " [" + strings.Join(item.Tags, ", ") + "]"
		}
		fmt.Printf("%s\t%s%s\n", item.ID[:min(8, len(item.ID))], item.Title, tags)
	}
	return nil
}

func copyClipboardCLI(text string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("pbcopy")
	case "windows":
		cmd = exec.Command("clip")
	default:
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd = exec.Command("wl-copy")
		} else {
			cmd = exec.Command("xclip", "-selection", "clipboard")
		}
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

type varList []string

func (v *varList) String() string { return strings.Join(*v, ",") }
func (v *varList) Set(s string) error {
	*v = append(*v, s)
	return nil
}
func (v varList) Map() map[string]string {
	m := make(map[string]string, len(v))
	for _, pair := range v {
		if k, val, ok := strings.Cut(pair, "="); ok {
			m[strings.TrimSpace(k)] = val
		}
	}
	return m
}

func printHelp() {
	fmt.Print("prompts - local prompt manager\n\nUsage:\n  prompts                      Launch desktop app\n  prompts web [--addr HOST:P]  Serve web UI locally\n  prompts ls [--folder F] [--tag T] [--json]\n  prompts search <query> [--limit N] [--json]\n  prompts copy <id-or-title> [--var k=v] [--stdout]\n  prompts add --title T --content C [--tags a,b]\n  prompts path | version\n")
}
