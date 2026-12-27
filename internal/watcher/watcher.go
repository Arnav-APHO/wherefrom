package watcher

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/wherefrom/wherefrom/internal/browsers"
	"github.com/wherefrom/wherefrom/internal/inspector"
	"github.com/wherefrom/wherefrom/internal/store"
)

// Config tunes watcher behavior.
type Config struct {
	Roots        []string
	Debounce     time.Duration
	KeepQuery    bool
	SkipBrowser  bool
	BrowserCache time.Duration
	Logger       *log.Logger
}

// Watcher monitors directories via OS kernel events (fsnotify), debounces partial downloads,
// captures provenance immediately on finalize, and preserves origins across renames/moves.
type Watcher struct {
	store  *store.Store
	insp   *inspector.Inspector
	cfg    Config
	logf   func(string, ...any)
	mu     sync.Mutex
	timers map[string]*time.Timer
	bidx   *browsers.Index
	bidxAt time.Time
}

// New constructs a Watcher.
func New(st *store.Store, cfg Config) *Watcher {
	if cfg.Debounce <= 0 {
		cfg.Debounce = 350 * time.Millisecond
	}
	if cfg.BrowserCache <= 0 {
		cfg.BrowserCache = 15 * time.Second
	}
	logf := func(format string, args ...any) {}
	if cfg.Logger != nil {
		logf = cfg.Logger.Printf
	}
	return &Watcher{
		store: st,
		insp: inspector.New(st, inspector.Options{
			KeepQuery:   cfg.KeepQuery,
			SkipBrowser: cfg.SkipBrowser,
		}),
		cfg:    cfg,
		logf:   logf,
		timers: make(map[string]*time.Timer),
	}
}

// Run blocks until ctx is canceled. It uses zero polling loops (pure kernel events).
func (w *Watcher) Run(ctx context.Context) error {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer fsw.Close()

	added := 0
	for _, root := range w.cfg.Roots {
		abs, err := filepath.Abs(filepath.Clean(root))
		if err != nil {
			continue
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			continue
		}
		if err := fsw.Add(abs); err != nil {
			w.logf("watch skipped %s: %v", abs, err)
			continue
		}
		_ = w.store.AddWatchRoot(abs)
		added++
		w.logf("watching %s", abs)
	}
	if added == 0 {
		w.logf("no valid watch directories found")
	}

	for {
		select {
		case <-ctx.Done():
			w.cancelTimers()
			return nil
		case ev, ok := <-fsw.Events:
			if !ok {
				return nil
			}
			w.handleEvent(ev)
		case err, ok := <-fsw.Errors:
			if !ok {
				return nil
			}
			w.logf("fsnotify error: %v", err)
		}
	}
}

func (w *Watcher) handleEvent(ev fsnotify.Event) {
	path := filepath.Clean(ev.Name)
	base := filepath.Base(path)
	if base == "" || strings.HasPrefix(base, ".") || inspector.IsPartialFile(path) {
		return
	}
	if ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename) {
		// Delay briefly so a paired Create event for the rename target runs right alongside it.
		w.schedule(path, func() {
			if _, err := os.Stat(path); os.IsNotExist(err) {
				_ = w.store.MarkMissing(path)
			}
		})
		return
	}
	if ev.Has(fsnotify.Create) || ev.Has(fsnotify.Write) {
		w.schedule(path, func() {
			w.processFile(path)
		})
	}
}

func (w *Watcher) schedule(path string, fn func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t, ok := w.timers[path]; ok {
		t.Stop()
	}
	w.timers[path] = time.AfterFunc(w.cfg.Debounce, func() {
		w.mu.Lock()
		delete(w.timers, path)
		w.mu.Unlock()
		fn()
	})
}

func (w *Watcher) cancelTimers() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for p, t := range w.timers {
		t.Stop()
		delete(w.timers, p)
	}
}

func (w *Watcher) processFile(path string) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return
	}
	var bidx *browsers.Index
	if !w.cfg.SkipBrowser {
		bidx = w.browserIndex()
	}
	view, renamed, err := w.insp.InspectFile(path, bidx)
	if err != nil {
		return
	}
	if renamed {
		w.logf("linked rename: %s", filepath.Base(path))
		return
	}
	if view != nil && view.BestEvent != nil && view.BestEvent.SourceDomain != "" {
		w.logf("captured: %s ← %s (%s)", view.File.Filename, view.BestEvent.SourceDomain, view.LayersSummary)
	}
}

func (w *Watcher) browserIndex() *browsers.Index {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.bidx == nil || time.Since(w.bidxAt) > w.cfg.BrowserCache {
		w.bidx = browsers.LoadAll()
		w.bidxAt = time.Now()
	}
	return w.bidx
}
