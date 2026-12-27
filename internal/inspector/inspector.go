package inspector

import (
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wherefrom/wherefrom/internal/browsers"
	"github.com/wherefrom/wherefrom/internal/fingerprint"
	"github.com/wherefrom/wherefrom/internal/metadata"
	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/store"
)

// PartialExtensions are temporary browser download extensions ignored until finalized.
var PartialExtensions = map[string]bool{
	".crdownload": true,
	".part":       true,
	".download":   true,
	".tmp":        true,
	".opdownload": true,
}

// IsPartialFile returns true for incomplete download placeholders or hidden OS metadata files.
func IsPartialFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	if base == "" || base == "desktop.ini" || base == "thumbs.db" || base == ".ds_store" {
		return true
	}
	ext := strings.ToLower(filepath.Ext(base))
	return PartialExtensions[ext]
}

// Options configures inspection and scanning behavior.
type Options struct {
	KeepQuery   bool
	SkipBrowser bool
}

// Inspector coordinates fingerprinting, OS metadata, browser DB snapshots, and persistence.
type Inspector struct {
	store *store.Store
	opts  Options
}

// New constructs an Inspector.
func New(st *store.Store, opts Options) *Inspector {
	return &Inspector{store: st, opts: opts}
}

// InspectFile inspects a single file, records its metadata and browser match into the store,
// and returns the hydrated FileView.
func (in *Inspector) InspectFile(path string, bidx *browsers.Index) (*model.FileView, bool, error) {
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return nil, false, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, false, err
	}
	if st.IsDir() {
		return nil, false, fs.ErrInvalid
	}

	fp, size, err := fingerprint.Compute(abs)
	if err != nil {
		return nil, false, err
	}
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(abs)))
	modTime := st.ModTime().UTC()

	res, err := in.store.UpsertFile(model.FileRecord{
		Fingerprint: fp,
		CurrentPath: abs,
		Filename:    filepath.Base(abs),
		FileSize:    size,
		MimeType:    mimeType,
		FirstSeenAt: modTime,
		LastSeenAt:  time.Now().UTC(),
	})
	if err != nil {
		return nil, false, err
	}

	// Layer 1a: OS native metadata (Zone.Identifier / kMDItemWhereFroms / XDG xattr).
	if meta, err := metadata.Read(abs); err == nil && meta != nil {
		ev := meta.ToEvent(res.FileID, modTime, in.opts.KeepQuery)
		_ = in.store.AddEvent(ev)
	}

	// Layer 1b: Read-only browser DB snapshot match.
	if bidx == nil && !in.opts.SkipBrowser {
		bidx = browsers.LoadAll()
	}
	if bidx != nil {
		if entry, conf, ok := bidx.Match(abs, size, modTime); ok {
			ev := entry.ToEvent(res.FileID, conf, in.opts.KeepQuery)
			_ = in.store.AddEvent(ev)
		}
	}

	view, err := in.store.GetFileByID(res.FileID)
	return view, res.Renamed, err
}

// ScanDir walks a directory tree (skipping partial downloads and hidden dotdirs),
// loads browser DB snapshots once, and indexes all files.
func (in *Inspector) ScanDir(root string) (model.ScanSummary, error) {
	start := time.Now()
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return model.ScanSummary{}, err
	}
	summary := model.ScanSummary{Root: absRoot}

	var bidx *browsers.Index
	if !in.opts.SkipBrowser {
		bidx = browsers.LoadAll()
	}

	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			summary.Errors++
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if IsPartialFile(path) {
			return nil
		}
		view, renamed, err := in.InspectFile(path, bidx)
		if err != nil {
			summary.Errors++
			return nil
		}
		summary.FilesScanned++
		if renamed {
			summary.Renamed++
		}
		if view != nil && view.BestEvent != nil && (view.BestEvent.SourceDomain != "" || view.BestEvent.HostURL != "") {
			summary.WithOrigin++
		} else {
			summary.WithoutMeta++
		}
		return nil
	})
	summary.DurationMs = time.Since(start).Milliseconds()
	return summary, err
}
