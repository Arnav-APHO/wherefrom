package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/wherefrom/wherefrom/internal/browsers"
	"github.com/wherefrom/wherefrom/internal/inspector"
	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/popup"
	"github.com/wherefrom/wherefrom/internal/server"
	"github.com/wherefrom/wherefrom/internal/shell"
	"github.com/wherefrom/wherefrom/internal/store"
	"github.com/wherefrom/wherefrom/internal/watcher"
)

const version = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(0)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "-h", "--help", "help":
		printUsage()
		return
	case "-v", "--version", "version":
		fmt.Printf("wherefrom %s\n", version)
		return
	case "inspect":
		err = cmdInspect(args)
	case "popup":
		err = cmdPopup(args)
	case "scan":
		err = cmdScan(args)
	case "search":
		err = cmdSearch(args)
	case "note":
		err = cmdNote(args)
	case "forgot":
		err = cmdForgot(args)
	case "export":
		err = cmdExport(args)
	case "watch":
		err = cmdWatch(args)
	case "ui":
		err = cmdUI(args)
	case "context-menu":
		err = cmdContextMenu(args)
	case "autostart":
		err = cmdAutostart(args)
	case "status":
		err = cmdStatus(args)
	case "token":
		err = cmdToken()
	default:
		// Allow `wherefrom <file>` shorthand directly.
		if strings.HasPrefix(cmd, "-") {
			err = fmt.Errorf("unknown flag: %s", cmd)
		} else {
			err = cmdInspect(os.Args[1:])
		}
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "wherefrom: %v\n", err)
		os.Exit(1)
	}
}

func openStore() (*store.Store, error) {
	p, err := model.DBPath()
	if err != nil {
		return nil, err
	}
	return store.Open(p)
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// reorderFlags moves flags (and their values) ahead of positional arguments so
// `wherefrom file.pdf --json` and `wherefrom note file.pdf "hi" --tags a,b` work naturally.
func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

func cmdInspect(args []string) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	keepQuery := fs.Bool("keep-query", false, "keep sensitive/tracking query params")
	skipBrowser := fs.Bool("no-browser", false, "skip browser history DB snapshot matching")
	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: wherefrom [inspect] <file> [--json] [--keep-query]")
	}
	target := fs.Arg(0)
	// If the user passed a directory shorthand (`wherefrom ~/Downloads`), scan it instead of failing.
	if st, serr := os.Stat(target); serr == nil && st.IsDir() {
		var pass []string
		if *asJSON {
			pass = append(pass, "--json")
		}
		if *keepQuery {
			pass = append(pass, "--keep-query")
		}
		if *skipBrowser {
			pass = append(pass, "--no-browser")
		}
		pass = append(pass, target)
		return cmdScan(pass)
	}

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	insp := inspector.New(st, inspector.Options{KeepQuery: *keepQuery, SkipBrowser: *skipBrowser})
	view, _, err := insp.InspectFile(target, nil)
	if err != nil {
		// Fall back to DB lookup if the file was moved/deleted.
		if existing, gerr := st.GetFileByPath(target); gerr == nil && existing != nil {
			view = existing
		} else {
			return err
		}
	}

	if *asJSON {
		return printJSON(view)
	}
	printFileCard(view)
	return nil
}

func cmdPopup(args []string) error {
	fs := flag.NewFlagSet("popup", flag.ContinueOnError)
	keepQuery := fs.Bool("keep-query", false, "keep sensitive/tracking query params")
	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: wherefrom popup <file>")
	}
	target := fs.Arg(0)

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	insp := inspector.New(st, inspector.Options{KeepQuery: *keepQuery})
	view, _, err := insp.InspectFile(target, nil)
	if err != nil {
		if existing, gerr := st.GetFileByPath(target); gerr == nil && existing != nil {
			view = existing
		} else {
			return err
		}
	}

	exe, _ := shell.ExecutablePath()
	if err := popup.Show(view, exe); err != nil {
		// Fall back cleanly to terminal card on non-Windows platforms.
		printFileCard(view)
	}
	return nil
}

func cmdScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	keepQuery := fs.Bool("keep-query", false, "keep sensitive/tracking query params")
	skipBrowser := fs.Bool("no-browser", false, "skip browser history DB snapshot matching")
	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		return err
	}
	var dirs []string
	if fs.NArg() > 0 {
		dirs = fs.Args()
	} else {
		dirs = model.DefaultWatchRoots()
		if len(dirs) == 0 {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			dirs = []string{filepath.Join(home, "Downloads")}
		}
	}

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	insp := inspector.New(st, inspector.Options{KeepQuery: *keepQuery, SkipBrowser: *skipBrowser})
	var summaries []model.ScanSummary
	for _, dir := range dirs {
		_ = st.AddWatchRoot(dir)
		sum, err := insp.ScanDir(dir)
		if err != nil {
			return err
		}
		summaries = append(summaries, sum)
	}

	if *asJSON {
		if len(summaries) == 1 {
			return printJSON(summaries[0])
		}
		return printJSON(summaries)
	}
	for _, sum := range summaries {
		fmt.Printf("Scanned %s in %d ms\n", sum.Root, sum.DurationMs)
		fmt.Printf("  Files: %d  ·  With origin: %d  ·  No metadata: %d  ·  Renamed: %d  ·  Errors: %d\n",
			sum.FilesScanned, sum.WithOrigin, sum.WithoutMeta, sum.Renamed, sum.Errors)
	}
	return nil
}

func cmdSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	limit := fs.Int("limit", 50, "max results")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"limit": true})); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: wherefrom search <query> [--json]")
	}
	query := strings.Join(fs.Args(), " ")

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	items, err := st.Search(query, *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(items)
	}
	printSearchResults(items)
	return nil
}

func cmdNote(args []string) error {
	fs := flag.NewFlagSet("note", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	tagFlag := fs.String("tags", "", "comma-separated tags")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"tags": true})); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return fmt.Errorf(`usage: wherefrom note <file> "<text>" [--tags a,b]`)
	}
	target := fs.Arg(0)
	text := strings.Join(fs.Args()[1:], " ")

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	view, err := st.GetFileByPath(target)
	if err != nil {
		return err
	}
	if view == nil {
		// Automatically index the file first so `wherefrom note` works seamlessly on day 1.
		insp := inspector.New(st, inspector.Options{})
		view, _, err = insp.InspectFile(target, nil)
		if err != nil {
			return err
		}
	}

	var tags []string
	if *tagFlag != "" {
		tags = strings.Split(*tagFlag, ",")
	}
	tags = append(tags, store.ExtractHashtags(text)...)
	if err := st.SetNote(view.File.ID, text, tags); err != nil {
		return err
	}

	updated, err := st.GetFileByID(view.File.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(updated)
	}
	printFileCard(updated)
	return nil
}

func cmdForgot(args []string) error {
	fs := flag.NewFlagSet("forgot", flag.ContinueOnError)
	days := fs.Int("days", 30, "minimum age in days")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"days": true})); err != nil {
		return err
	}

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	groups, err := st.Forgot(*days)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(groups)
	}
	printForgotGroups(groups, *days)
	return nil
}

func cmdExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	format := fs.String("format", "json", "output format: json or csv")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"format": true})); err != nil {
		return err
	}

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	items, err := st.ListFiles("", "", 10000)
	if err != nil {
		return err
	}

	switch strings.ToLower(*format) {
	case "json":
		return printJSON(items)
	case "csv":
		w := csv.NewWriter(os.Stdout)
		_ = w.Write([]string{"filename", "path", "size_bytes", "domain", "app", "page_title", "host_url", "recorded_at", "confidence", "note", "tags"})
		for _, v := range items {
			var domain, app, title, hostURL, recAt, conf, noteText, tags string
			if v.BestEvent != nil {
				domain = v.BestEvent.SourceDomain
				app = v.BestEvent.SourceApp
				title = v.BestEvent.PageTitle
				hostURL = v.BestEvent.HostURL
				recAt = v.BestEvent.RecordedAt.Format(time.RFC3339)
				conf = fmt.Sprintf("%d", v.BestEvent.Confidence)
			}
			if v.Note != nil {
				noteText = v.Note.Text
				tags = strings.Join(v.Note.Tags, ",")
			}
			_ = w.Write([]string{
				v.File.Filename,
				v.File.CurrentPath,
				fmt.Sprintf("%d", v.File.FileSize),
				domain, app, title, hostURL, recAt, conf, noteText, tags,
			})
		}
		w.Flush()
		return w.Error()
	default:
		return fmt.Errorf("unsupported format %q (use json or csv)", *format)
	}
}

func cmdWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	keepQuery := fs.Bool("keep-query", false, "keep sensitive/tracking query params")
	skipBrowser := fs.Bool("no-browser", false, "skip browser history DB snapshot matching")
	quiet := fs.Bool("quiet", false, "suppress event logs")
	listenPort := fs.Int("listen", 0, "optional 127.0.0.1 HTTP port for local UI & browser extension bridge")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"listen": true})); err != nil {
		return err
	}

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	roots := fs.Args()
	if len(roots) == 0 {
		roots, _ = st.WatchRoots()
	}
	if len(roots) == 0 {
		roots = model.DefaultWatchRoots()
	}

	var logger *log.Logger
	if !*quiet {
		logger = log.New(os.Stderr, "[wherefrom] ", log.LstdFlags)
	}

	if *listenPort > 0 {
		tok, err := server.LoadOrCreateToken()
		if err != nil {
			return err
		}
		insp := inspector.New(st, inspector.Options{KeepQuery: *keepQuery, SkipBrowser: *skipBrowser})
		srv := server.New(st, insp, tok)
		srv.SetKeepQuery(*keepQuery)
		go func() {
			err := srv.ListenAndServe(*listenPort, func(url string) {
				if logger != nil {
					logger.Printf("local bridge/UI listening at %s (127.0.0.1 only)", url)
				}
			})
			if err != nil && logger != nil {
				logger.Printf("local listener stopped: %v", err)
			}
		}()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	w := watcher.New(st, watcher.Config{
		Roots:       roots,
		KeepQuery:   *keepQuery,
		SkipBrowser: *skipBrowser,
		Logger:      logger,
	})
	return w.Run(ctx)
}

func cmdContextMenu(args []string) error {
	action := "status"
	if len(args) > 0 {
		action = strings.ToLower(args[0])
	}
	switch action {
	case "install":
		exe, err := shell.ExecutablePath()
		if err != nil {
			return err
		}
		st, err := shell.InstallContextMenu(exe)
		if err != nil {
			return err
		}
		fmt.Println(st.Detail)
		return nil
	case "uninstall", "remove":
		st, err := shell.UninstallContextMenu()
		if err != nil {
			return err
		}
		fmt.Println(st.Detail)
		return nil
	case "status":
		st := shell.ContextMenuStatus()
		state := "not installed"
		if st.Installed {
			state = "installed"
		}
		fmt.Printf("Context menu: %s (%s)\n", state, st.Target)
		if st.Detail != "" {
			fmt.Println(" ", st.Detail)
		}
		return nil
	default:
		return fmt.Errorf("usage: wherefrom context-menu install|uninstall|status")
	}
}

func cmdAutostart(args []string) error {
	action := "status"
	if len(args) > 0 {
		action = strings.ToLower(args[0])
	}
	switch action {
	case "enable", "install":
		exe, err := shell.ExecutablePath()
		if err != nil {
			return err
		}
		st, err := shell.EnableAutostart(exe)
		if err != nil {
			return err
		}
		fmt.Println(st.Detail)
		return nil
	case "disable", "uninstall", "remove":
		st, err := shell.DisableAutostart()
		if err != nil {
			return err
		}
		fmt.Println(st.Detail)
		return nil
	case "status":
		st := shell.AutostartStatus()
		state := "disabled"
		if st.Installed {
			state = "enabled"
		}
		fmt.Printf("Autostart: %s (%s)\n", state, st.Target)
		return nil
	default:
		return fmt.Errorf("usage: wherefrom autostart enable|disable|status")
	}
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		return err
	}

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	stats, err := st.Stats()
	if err != nil {
		return err
	}
	profiles := browsers.DiscoverProfiles()
	browserNames := make([]string, 0, len(profiles))
	seen := make(map[string]bool)
	for _, p := range profiles {
		if !seen[p.Browser] {
			seen[p.Browser] = true
			browserNames = append(browserNames, p.Browser)
		}
	}
	cm := shell.ContextMenuStatus()
	au := shell.AutostartStatus()
	roots, _ := st.WatchRoots()

	if *asJSON {
		return printJSON(map[string]any{
			"version":      version,
			"stats":        stats,
			"browsers":     browserNames,
			"watch_roots":  roots,
			"context_menu": cm,
			"autostart":    au,
		})
	}

	fmt.Printf("  %s  ·  v%s\n", colorize("1", "wherefrom"), version)
	fmt.Printf("  ├─ %-14s %s  (%s)\n", "Database:", stats.DBPath, formatBytes(stats.DBSizeBytes))
	fmt.Printf("  ├─ %-14s %d tracked  ·  %d with origin  ·  %d with notes  (%s)\n",
		"Library:", stats.TotalFiles, stats.WithOrigin, stats.WithNote, formatBytes(stats.TotalSize))
	bList := "none found"
	if len(browserNames) > 0 {
		bList = strings.Join(browserNames, ", ")
	}
	fmt.Printf("  ├─ %-14s %s  (%d profile(s))\n", "Browsers:", bList, len(profiles))
	cmLabel := "not installed"
	if cm.Installed {
		cmLabel = "installed"
	}
	auLabel := "disabled"
	if au.Installed {
		auLabel = "enabled"
	}
	fmt.Printf("  ├─ %-14s %s\n", "Right-click:", cmLabel)
	fmt.Printf("  ├─ %-14s %s\n", "Autostart:", auLabel)
	if len(roots) > 0 {
		fmt.Printf("  └─ %-14s %s\n", "Folders:", strings.Join(roots, ", "))
	} else {
		fmt.Printf("  └─ %-14s (default: Downloads & Desktop)\n", "Folders:")
	}
	if runtime.GOOS == "windows" && cm.Installed {
		fmt.Println("\n  Tip: On Windows 11, right-click any file → Show more options → Where is this from?")
	}
	return nil
}

func cmdToken() error {
	tok, err := server.LoadOrCreateToken()
	if err != nil {
		return err
	}
	fmt.Println(tok)
	return nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func cmdUI(args []string) error {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	port := fs.Int("port", 47821, "localhost port to bind (127.0.0.1 only)")
	keepQuery := fs.Bool("keep-query", false, "keep sensitive/tracking query params on rescan")
	noOpen := fs.Bool("no-open", false, "do not automatically open the browser")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"port": true})); err != nil {
		return err
	}

	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	tok, err := server.LoadOrCreateToken()
	if err != nil {
		return err
	}
	insp := inspector.New(st, inspector.Options{KeepQuery: *keepQuery})
	srv := server.New(st, insp, tok)
	srv.SetKeepQuery(*keepQuery)

	return srv.ListenAndServe(*port, func(url string) {
		fmt.Printf("wherefrom UI running at %s (127.0.0.1 only · press Ctrl+C to stop)\n", url)
		if !*noOpen {
			openBrowser(url)
		}
	})
}

func printUsage() {
	fmt.Print(`wherefrom — local-first file provenance tracker

Usage:
  wherefrom <file|dir>              Inspect a file (or scan a directory)
  wherefrom scan [dir...]           Scan folders (default: Downloads & Desktop)
  wherefrom search <query>          Full-text search filenames, domains, titles, notes
  wherefrom note <file> "<text>"    Attach a 1-line note (supports #tags)
  wherefrom forgot [--days 30]      List old/unannotated files grouped by origin (read-only)
  wherefrom watch [dir...]          Run background fsnotify watcher (--listen 47821 for bridge/UI)
  wherefrom ui [--port 47821]       Open local web dashboard on 127.0.0.1 (--no-open to skip browser)
  wherefrom status                  Show DB stats, browsers, right-click & autostart status
  wherefrom context-menu <action>   install | uninstall | status (per-user right-click menu)
  wherefrom autostart <action>      enable | disable | status (opt-in watcher on login)
  wherefrom token                   Print local API token (for optional browser extension)
  wherefrom export [--format json]  Export database as JSON or CSV
  wherefrom version                 Print version

Flags:
  --json         Machine-readable JSON output (inspect, scan, search, note, forgot, status)
  --keep-query   Disable default scrubbing of secret/tracking URL query parameters
`)
}
