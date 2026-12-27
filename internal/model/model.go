package model

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// FileRecord represents an indexed file on disk.
type FileRecord struct {
	ID          int64     `json:"id"`
	Fingerprint string    `json:"fingerprint"`
	CurrentPath string    `json:"current_path"`
	Filename    string    `json:"filename"`
	FileSize    int64     `json:"file_size"`
	MimeType    string    `json:"mime_type,omitempty"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	IsMissing   bool      `json:"is_missing"`
}

// ProvenanceEvent records a single piece of origin evidence for a file.
type ProvenanceEvent struct {
	ID           int64     `json:"id"`
	FileID       int64     `json:"file_id"`
	SourceLayer  string    `json:"source_layer"` // zone_id | xattr_plist | xattr_xdg | browser_db | extension | rename | manual
	HostURL      string    `json:"host_url,omitempty"`
	ReferrerURL  string    `json:"referrer_url,omitempty"`
	SourceDomain string    `json:"source_domain,omitempty"`
	SourceApp    string    `json:"source_app,omitempty"`
	PageTitle    string    `json:"page_title,omitempty"`
	ZoneID       *int      `json:"zone_id,omitempty"`
	RecordedAt   time.Time `json:"recorded_at"`
	Confidence   int       `json:"confidence"` // 0..100
}

// Note holds a user-authored explanation and tags for a file.
type Note struct {
	FileID    int64     `json:"file_id"`
	Text      string    `json:"note"`
	Tags      []string  `json:"tags,omitempty"`
	Pinned    bool      `json:"pinned,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RiskBadge is a deterministic local-only safety indicator.
type RiskBadge struct {
	Level  string `json:"level"`  // "none" | "info" | "caution"
	Reason string `json:"reason"` // human-readable explanation
}

// FileView combines a file with its best provenance, all events, note, and risk badge.
type FileView struct {
	File          FileRecord        `json:"file"`
	BestEvent     *ProvenanceEvent  `json:"best_event,omitempty"`
	Events        []ProvenanceEvent `json:"events,omitempty"`
	Note          *Note             `json:"note,omitempty"`
	Risk          RiskBadge         `json:"risk"`
	Category      string            `json:"category"` // pdf | image | installer | archive | document | media | other
	LayersSummary string            `json:"layers_summary,omitempty"`
}

// ForgotGroup aggregates old/unannotated files by origin domain.
type ForgotGroup struct {
	Domain    string     `json:"domain"`
	Count     int        `json:"count"`
	TotalSize int64      `json:"total_size"`
	Files     []FileView `json:"files"`
}

// Stats summarizes the local database for the privacy/status badge.
type Stats struct {
	TotalFiles   int64  `json:"total_files"`
	WithOrigin   int64  `json:"with_origin"`
	WithNote     int64  `json:"with_note"`
	TotalSize    int64  `json:"total_size"`
	DBSizeBytes  int64  `json:"db_size_bytes"`
	DBPath       string `json:"db_path"`
	WatchedRoots int    `json:"watched_roots"`
}

// ScanSummary describes the result of a directory scan.
type ScanSummary struct {
	Root         string        `json:"root"`
	FilesScanned int           `json:"files_scanned"`
	WithOrigin   int           `json:"with_origin"`
	WithoutMeta  int           `json:"without_meta"`
	Renamed      int           `json:"renamed"`
	Errors       int           `json:"errors"`
	DurationMs   int64         `json:"duration_ms"`
}

// DataDir returns the OS-standard directory for wherefrom's SQLite DB and token.
// It honors WHEREFROM_DATA_DIR for isolated testing or portable use.
func DataDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("WHEREFROM_DATA_DIR")); override != "" {
		return filepath.Clean(override), nil
	}
	switch runtime.GOOS {
	case "windows":
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, "wherefrom"), nil
		}
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(base, "wherefrom"), nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", "wherefrom"), nil
	default:
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return filepath.Join(xdg, "wherefrom"), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "share", "wherefrom"), nil
	}
}

// DBPath returns the default SQLite database file path.
func DBPath() (string, error) {
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "wherefrom.db"), nil
}

// DefaultWatchRoots returns ~/Downloads (and ~/Desktop if present).
func DefaultWatchRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	candidates := []string{
		filepath.Join(home, "Downloads"),
		filepath.Join(home, "Desktop"),
	}
	var out []string
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			out = append(out, c)
		}
	}
	return out
}

// NormalizePathKey returns a canonical lookup key for a file path.
// Windows paths are case-insensitive, so we lowercase them for uniqueness.
func NormalizePathKey(p string) string {
	cleaned := filepath.Clean(p)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

// FileCategory maps a filename extension to a lightweight UI filter category.
func FileCategory(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".pdf":
		return "pdf"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".heic", ".avif":
		return "image"
	case ".exe", ".msi", ".msix", ".dmg", ".pkg", ".deb", ".rpm", ".appimage", ".bat", ".cmd", ".ps1", ".sh":
		return "installer"
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar":
		return "archive"
	case ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".odt", ".ods", ".csv", ".txt", ".md", ".rtf":
		return "document"
	case ".mp4", ".mkv", ".mov", ".avi", ".webm", ".mp3", ".wav", ".flac", ".m4a", ".ogg":
		return "media"
	default:
		return "other"
	}
}
