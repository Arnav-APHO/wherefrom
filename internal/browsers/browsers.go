package browsers

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/sanitize"
)

// DownloadEntry is a normalized download record extracted from a browser history DB.
type DownloadEntry struct {
	BrowserApp  string
	TargetPath  string
	Filename    string
	FileSize    int64
	HostURL     string
	ReferrerURL string
	PageTitle   string
	MimeType    string
	DownloadAt  time.Time
}

// Profile identifies a discovered local browser database.
type Profile struct {
	Browser string // Chrome, Edge, Brave, Vivaldi, Chromium, Arc, Firefox
	Family  string // "chromium" | "firefox"
	DBPath  string
}

// Index holds all discovered browser download entries for fast matching during scans.
type Index struct {
	byPath map[string][]DownloadEntry
	byName map[string][]DownloadEntry
	all    []DownloadEntry
}

// NewIndex builds a lookup index from download entries.
func NewIndex(entries []DownloadEntry) *Index {
	idx := &Index{
		byPath: make(map[string][]DownloadEntry, len(entries)),
		byName: make(map[string][]DownloadEntry, len(entries)),
		all:    entries,
	}
	for _, e := range entries {
		if e.TargetPath != "" {
			key := model.NormalizePathKey(e.TargetPath)
			idx.byPath[key] = append(idx.byPath[key], e)
		}
		name := e.Filename
		if name == "" && e.TargetPath != "" {
			name = filepath.Base(e.TargetPath)
		}
		if name != "" {
			nkey := normalizeName(name)
			idx.byName[nkey] = append(idx.byName[nkey], e)
		}
	}
	return idx
}

func normalizeName(s string) string {
	s = strings.TrimSpace(s)
	if runtime.GOOS == "windows" {
		return strings.ToLower(s)
	}
	return s
}

// Len returns the number of indexed browser downloads.
func (idx *Index) Len() int {
	if idx == nil {
		return 0
	}
	return len(idx.all)
}

// Match finds the best matching browser download for a local file path, size, and mtime.
// It returns the matched entry, confidence score (0..100), and whether a match was found.
func (idx *Index) Match(filePath string, fileSize int64, modTime time.Time) (DownloadEntry, int, bool) {
	if idx == nil || len(idx.all) == 0 {
		return DownloadEntry{}, 0, false
	}

	// 1. Exact destination path match (highest confidence).
	pkey := model.NormalizePathKey(filePath)
	if list := idx.byPath[pkey]; len(list) > 0 {
		best := pickBestTime(list, modTime, fileSize)
		return best, 95, true
	}

	// 2. Exact filename + file size match (great when user moved the file).
	nkey := normalizeName(filepath.Base(filePath))
	if list := idx.byName[nkey]; len(list) > 0 {
		for _, e := range list {
			if fileSize > 0 && e.FileSize > 0 && e.FileSize == fileSize {
				return e, 82, true
			}
		}
		// 3. Exact filename + download timestamp within 15 minutes of file mtime.
		for _, e := range list {
			if !e.DownloadAt.IsZero() && !modTime.IsZero() {
				diff := e.DownloadAt.Sub(modTime)
				if diff < 0 {
					diff = -diff
				}
				if diff <= 15*time.Minute {
					return e, 72, true
				}
			}
		}
	}

	// 4. Fuzzy match: exact non-trivial size (> 4 KB) + close timestamp (<= 2 minutes).
	if fileSize > 4096 && !modTime.IsZero() {
		var best DownloadEntry
		var bestDiff time.Duration
		found := false
		for _, e := range idx.all {
			if e.FileSize != fileSize || e.DownloadAt.IsZero() {
				continue
			}
			diff := e.DownloadAt.Sub(modTime)
			if diff < 0 {
				diff = -diff
			}
			if diff <= 2*time.Minute && (!found || diff < bestDiff) {
				best = e
				bestDiff = diff
				found = true
			}
		}
		if found {
			return best, 55, true
		}
	}

	return DownloadEntry{}, 0, false
}

func pickBestTime(list []DownloadEntry, modTime time.Time, fileSize int64) DownloadEntry {
	if len(list) == 1 {
		return list[0]
	}
	best := list[0]
	bestScore := -1
	for _, e := range list {
		score := 0
		if fileSize > 0 && e.FileSize == fileSize {
			score += 10
		}
		if !e.DownloadAt.IsZero() && (best.DownloadAt.IsZero() || e.DownloadAt.After(best.DownloadAt)) {
			score += 1
		}
		if score > bestScore {
			best = e
			bestScore = score
		}
	}
	return best
}

// ToEvent converts a matched browser download into a sanitized ProvenanceEvent.
func (e DownloadEntry) ToEvent(fileID int64, confidence int, keepQuery bool) model.ProvenanceEvent {
	host := sanitize.ScrubURL(e.HostURL, keepQuery)
	ref := sanitize.ScrubURL(e.ReferrerURL, keepQuery)
	domain := sanitize.ExtractDomain(host, ref)
	rec := e.DownloadAt
	if rec.IsZero() {
		rec = time.Now().UTC()
	}
	return model.ProvenanceEvent{
		FileID:       fileID,
		SourceLayer:  "browser_db",
		HostURL:      host,
		ReferrerURL:  ref,
		SourceDomain: domain,
		SourceApp:    e.BrowserApp,
		PageTitle:    strings.TrimSpace(e.PageTitle),
		RecordedAt:   rec.UTC(),
		Confidence:   confidence,
	}
}

// LoadAll discovers local browser profiles, snapshots each SQLite DB to a temp copy,
// queries downloads read-only, deletes the temp copy immediately, and returns an Index.
// Errors on individual locked/corrupt profiles are skipped gracefully.
func LoadAll() *Index {
	profiles := DiscoverProfiles()
	var entries []DownloadEntry
	for _, p := range profiles {
		var list []DownloadEntry
		var err error
		switch p.Family {
		case "chromium":
			list, err = ReadChromiumDB(p.DBPath, p.Browser)
		case "firefox":
			list, err = ReadFirefoxDB(p.DBPath, p.Browser)
		}
		if err == nil && len(list) > 0 {
			entries = append(entries, list...)
		}
	}
	return NewIndex(entries)
}

// copyDBToTemp copies a SQLite DB plus optional -wal and -shm sidecars into a fresh temp dir.
// Callers must defer cleanup().
func copyDBToTemp(srcPath string) (dstPath string, cleanup func(), err error) {
	tmpDir, err := os.MkdirTemp("", "wherefrom-bdb-*")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() {
		_ = os.RemoveAll(tmpDir)
	}

	base := filepath.Base(srcPath)
	dstPath = filepath.Join(tmpDir, base)
	if err := copyFile(srcPath, dstPath); err != nil {
		cleanup()
		return "", nil, err
	}
	// Best-effort copy of WAL / SHM sidecars so recent uncommitted transactions are visible.
	for _, suffix := range []string{"-wal", "-shm"} {
		side := srcPath + suffix
		if st, err := os.Stat(side); err == nil && !st.IsDir() {
			_ = copyFile(side, dstPath+suffix)
		}
	}
	return dstPath, cleanup, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// sqliteRODSN builds a read-only file: URI DSN for modernc.org/sqlite.
func sqliteRODSN(path string) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		// Windows drive path C:/... -> /C:/...
		slash = "/" + slash
	}
	u := &url.URL{
		Scheme: "file",
		Path:   slash,
	}
	q := u.Query()
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout(2000)")
	u.RawQuery = q.Encode()
	return u.String()
}

// DiscoverProfiles finds default Chromium-family and Firefox profile DBs for the current OS.
func DiscoverProfiles() []Profile {
	var profiles []Profile

	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	type rootSpec struct {
		browser string
		family  string
		dir     string
	}
	var roots []rootSpec

	switch runtime.GOOS {
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		roaming := os.Getenv("APPDATA")
		if local != "" {
			roots = append(roots,
				rootSpec{"Chrome", "chromium", filepath.Join(local, "Google", "Chrome", "User Data")},
				rootSpec{"Edge", "chromium", filepath.Join(local, "Microsoft", "Edge", "User Data")},
				rootSpec{"Brave", "chromium", filepath.Join(local, "BraveSoftware", "Brave-Browser", "User Data")},
				rootSpec{"Vivaldi", "chromium", filepath.Join(local, "Vivaldi", "User Data")},
				rootSpec{"Chromium", "chromium", filepath.Join(local, "Chromium", "User Data")},
				rootSpec{"Arc", "chromium", filepath.Join(local, "Packages", "TheBrowserCompany.Arc_ttt1ap7aakyb4", "LocalCache", "Local", "Arc", "User Data")},
			)
		}
		if roaming != "" {
			roots = append(roots,
				rootSpec{"Firefox", "firefox", filepath.Join(roaming, "Mozilla", "Firefox", "Profiles")},
			)
		}
	case "darwin":
		sup := filepath.Join(home, "Library", "Application Support")
		roots = append(roots,
			rootSpec{"Chrome", "chromium", filepath.Join(sup, "Google", "Chrome")},
			rootSpec{"Edge", "chromium", filepath.Join(sup, "Microsoft Edge")},
			rootSpec{"Brave", "chromium", filepath.Join(sup, "BraveSoftware", "Brave-Browser")},
			rootSpec{"Vivaldi", "chromium", filepath.Join(sup, "Vivaldi")},
			rootSpec{"Chromium", "chromium", filepath.Join(sup, "Chromium")},
			rootSpec{"Arc", "chromium", filepath.Join(sup, "Arc", "User Data")},
			rootSpec{"Firefox", "firefox", filepath.Join(sup, "Firefox", "Profiles")},
		)
	default: // linux and BSDs
		cfg := os.Getenv("XDG_CONFIG_HOME")
		if cfg == "" {
			cfg = filepath.Join(home, ".config")
		}
		roots = append(roots,
			rootSpec{"Chrome", "chromium", filepath.Join(cfg, "google-chrome")},
			rootSpec{"Edge", "chromium", filepath.Join(cfg, "microsoft-edge")},
			rootSpec{"Brave", "chromium", filepath.Join(cfg, "BraveSoftware", "Brave-Browser")},
			rootSpec{"Vivaldi", "chromium", filepath.Join(cfg, "vivaldi")},
			rootSpec{"Chromium", "chromium", filepath.Join(cfg, "chromium")},
			rootSpec{"Firefox", "firefox", filepath.Join(home, ".mozilla", "firefox")},
		)
	}

	for _, r := range roots {
		entries, err := os.ReadDir(r.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			var dbFile string
			switch r.family {
			case "chromium":
				name := e.Name()
				if name != "Default" && !strings.HasPrefix(name, "Profile ") {
					continue
				}
				dbFile = filepath.Join(r.dir, name, "History")
			case "firefox":
				dbFile = filepath.Join(r.dir, e.Name(), "places.sqlite")
			}
			if st, err := os.Stat(dbFile); err == nil && !st.IsDir() {
				profiles = append(profiles, Profile{
					Browser: r.browser,
					Family:  r.family,
					DBPath:  dbFile,
				})
			}
		}
	}
	return profiles
}

func fileURIToPath(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return ""
	}
	p, err := url.PathUnescape(u.Path)
	if err != nil {
		p = u.Path
	}
	// Windows file:///C:/Users/... -> C:\Users\...
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		// UNC path file://server/share/...
		return filepath.FromSlash(fmt.Sprintf("//%s%s", u.Host, p))
	}
	return filepath.FromSlash(p)
}
