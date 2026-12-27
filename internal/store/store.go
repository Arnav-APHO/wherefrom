package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/sanitize"
)

// Store wraps the pure-Go SQLite + FTS5 local provenance database.
type Store struct {
	db     *sql.DB
	dbPath string
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS files (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    fingerprint     TEXT NOT NULL,
    current_path    TEXT NOT NULL UNIQUE,
    filename        TEXT NOT NULL,
    file_size       INTEGER NOT NULL,
    mime_type       TEXT,
    first_seen_at   DATETIME NOT NULL,
    last_seen_at    DATETIME NOT NULL,
    is_missing      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS provenance_events (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    file_id         INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    source_layer    TEXT NOT NULL,
    host_url        TEXT,
    referrer_url    TEXT,
    source_domain   TEXT,
    source_app      TEXT,
    page_title      TEXT,
    zone_id         INTEGER,
    recorded_at     DATETIME NOT NULL,
    confidence      INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS notes (
    file_id         INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
    note            TEXT NOT NULL,
    tags            TEXT,
    pinned          INTEGER NOT NULL DEFAULT 0,
    updated_at      DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS watch_roots (
    path            TEXT PRIMARY KEY,
    enabled         INTEGER NOT NULL DEFAULT 1,
    added_at        DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_files_fingerprint ON files(fingerprint);
CREATE INDEX IF NOT EXISTS idx_events_domain ON provenance_events(source_domain);
CREATE INDEX IF NOT EXISTS idx_events_file_id ON provenance_events(file_id);

CREATE VIRTUAL TABLE IF NOT EXISTS search_fts USING fts5(
    file_id UNINDEXED,
    filename,
    source_domain,
    page_title,
    note,
    tags
);
`

// Open opens (creating parent dirs and schema if needed) the SQLite database in WAL mode.
func Open(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)",
		filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite handles concurrent writers best through a single pooled connection in-process.
	db.SetMaxOpenConns(1)
	var userVersion int
	_ = db.QueryRow(`PRAGMA user_version`).Scan(&userVersion)
	if userVersion < 1 {
		if _, err := db.Exec(schemaSQL); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("init schema: %w", err)
		}
		_, _ = db.Exec(`PRAGMA user_version = 1`)
	}
	if userVersion < 3 {
		rescrubStoredURLs(db)
		_, _ = db.Exec(`PRAGMA user_version = 3`)
	}
	return &Store{db: db, dbPath: dbPath}, nil
}

func rescrubStoredURLs(db *sql.DB) {
	rows, err := db.Query(`SELECT id, COALESCE(host_url,''), COALESCE(referrer_url,'') FROM provenance_events`)
	if err != nil {
		return
	}
	type upd struct {
		id   int64
		h, r string
	}
	var updates []upd
	for rows.Next() {
		var id int64
		var h, r string
		if err := rows.Scan(&id, &h, &r); err == nil {
			nh := sanitize.ScrubURL(h, false)
			nr := sanitize.ScrubURL(r, false)
			if nh != h || nr != r {
				updates = append(updates, upd{id, nh, nr})
			}
		}
	}
	_ = rows.Close()
	if len(updates) == 0 {
		return
	}
	tx, err := db.Begin()
	if err != nil {
		return
	}
	stmt, err := tx.Prepare(`UPDATE provenance_events SET host_url=?, referrer_url=? WHERE id=?`)
	if err != nil {
		_ = tx.Rollback()
		return
	}
	defer stmt.Close()
	for _, u := range updates {
		if _, err := stmt.Exec(u.h, u.r, u.id); err != nil {
			_ = tx.Rollback()
			return
		}
	}
	_ = tx.Commit()
}

// Close closes the underlying database.
func (s *Store) Close() error {
	return s.db.Close()
}

// DBPath returns the path to the SQLite database file.
func (s *Store) DBPath() string {
	return s.dbPath
}

// UpsertFileResult describes whether a file was newly inserted, updated, or linked from a rename.
type UpsertFileResult struct {
	FileID  int64
	Renamed bool
	OldPath string
}

// UpsertFile inserts or updates a file record. If the exact path is new, it checks for a
// missing file with the same fingerprint so renames/moves preserve provenance & notes.
func (s *Store) UpsertFile(rec model.FileRecord) (UpsertFileResult, error) {
	now := time.Now().UTC()
	if rec.FirstSeenAt.IsZero() {
		rec.FirstSeenAt = now
	}
	if rec.LastSeenAt.IsZero() {
		rec.LastSeenAt = now
	}
	cleanedPath := filepath.Clean(rec.CurrentPath)
	if abs, err := filepath.Abs(cleanedPath); err == nil {
		cleanedPath = abs
	}

	// 1. Existing path match (exact or case-insensitive on Windows via lookup).
	if existingID, err := s.findFileIDByPath(cleanedPath); err == nil && existingID > 0 {
		_, err = s.db.Exec(`
			UPDATE files
			SET fingerprint=?, current_path=?, filename=?, file_size=?, mime_type=?, last_seen_at=?, is_missing=0
			WHERE id=?`,
			rec.Fingerprint, cleanedPath, rec.Filename, rec.FileSize, rec.MimeType, rec.LastSeenAt.UTC(), existingID)
		if err != nil {
			return UpsertFileResult{}, err
		}
		_ = s.syncFTS(existingID)
		return UpsertFileResult{FileID: existingID}, nil
	}

	// 2. Rename/move detection: look for another record with the same fingerprint whose
	//    recorded path no longer exists on disk (or is already flagged missing).
	if rec.Fingerprint != "" {
		rows, err := s.db.Query(`SELECT id, current_path, is_missing FROM files WHERE fingerprint=? ORDER BY last_seen_at DESC`, rec.Fingerprint)
		if err == nil {
			type cand struct {
				id      int64
				path    string
				missing bool
			}
			var cands []cand
			for rows.Next() {
				var c cand
				var miss int
				if err := rows.Scan(&c.id, &c.path, &miss); err == nil {
					c.missing = miss != 0
					cands = append(cands, c)
				}
			}
			_ = rows.Close()

			for _, c := range cands {
				if c.missing || fileGone(c.path) {
					_, err = s.db.Exec(`
						UPDATE files
						SET current_path=?, filename=?, file_size=?, mime_type=?, last_seen_at=?, is_missing=0
						WHERE id=?`,
						cleanedPath, rec.Filename, rec.FileSize, rec.MimeType, rec.LastSeenAt.UTC(), c.id)
					if err != nil {
						return UpsertFileResult{}, err
					}
					_, _ = s.db.Exec(`
						INSERT INTO provenance_events (file_id, source_layer, source_app, page_title, recorded_at, confidence)
						VALUES (?, 'rename', 'wherefrom', ?, ?, 80)`,
						c.id, fmt.Sprintf("Moved from %s", filepath.Base(c.path)), now)
					_ = s.syncFTS(c.id)
					return UpsertFileResult{FileID: c.id, Renamed: true, OldPath: c.path}, nil
				}
			}
		}
	}

	// 3. Brand new file record.
	res, err := s.db.Exec(`
		INSERT INTO files (fingerprint, current_path, filename, file_size, mime_type, first_seen_at, last_seen_at, is_missing)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0)`,
		rec.Fingerprint, cleanedPath, rec.Filename, rec.FileSize, rec.MimeType, rec.FirstSeenAt.UTC(), rec.LastSeenAt.UTC())
	if err != nil {
		return UpsertFileResult{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return UpsertFileResult{}, err
	}
	_ = s.syncFTS(id)
	return UpsertFileResult{FileID: id}, nil
}

func fileGone(p string) bool {
	_, err := os.Stat(p)
	return errors.Is(err, os.ErrNotExist)
}

func (s *Store) findFileIDByPath(p string) (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM files WHERE current_path=?`, p).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	// Case-insensitive fallback (for Windows drive/case differences).
	err = s.db.QueryRow(`SELECT id FROM files WHERE LOWER(current_path)=LOWER(?)`, p).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// MarkMissing flags a file path as missing on disk without deleting its provenance or note.
func (s *Store) MarkMissing(p string) error {
	cleaned := filepath.Clean(p)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	_, err := s.db.Exec(`UPDATE files SET is_missing=1 WHERE LOWER(current_path)=LOWER(?)`, cleaned)
	return err
}

// AddEvent inserts a provenance event unless an identical (file_id, source_layer, host_url, referrer_url) exists.
func (s *Store) AddEvent(ev model.ProvenanceEvent) error {
	var existing int
	err := s.db.QueryRow(`
		SELECT COUNT(*) FROM provenance_events
		WHERE file_id=? AND source_layer=? AND COALESCE(host_url,'')=? AND COALESCE(referrer_url,'')=? AND COALESCE(source_app,'')=?`,
		ev.FileID, ev.SourceLayer, ev.HostURL, ev.ReferrerURL, ev.SourceApp).Scan(&existing)
	if err == nil && existing > 0 {
		// Upgrade confidence/title if newly richer.
		if ev.PageTitle != "" {
			_, _ = s.db.Exec(`
				UPDATE provenance_events SET page_title=?
				WHERE file_id=? AND source_layer=? AND COALESCE(host_url,'')=? AND COALESCE(page_title,'')=''`,
				ev.PageTitle, ev.FileID, ev.SourceLayer, ev.HostURL)
			_ = s.syncFTS(ev.FileID)
		}
		return nil
	}
	var zone any
	if ev.ZoneID != nil {
		zone = *ev.ZoneID
	}
	recAt := ev.RecordedAt
	if recAt.IsZero() {
		recAt = time.Now().UTC()
	}
	_, err = s.db.Exec(`
		INSERT INTO provenance_events
			(file_id, source_layer, host_url, referrer_url, source_domain, source_app, page_title, zone_id, recorded_at, confidence)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.FileID, ev.SourceLayer, ev.HostURL, ev.ReferrerURL, ev.SourceDomain, ev.SourceApp, ev.PageTitle, zone, recAt.UTC(), ev.Confidence)
	if err != nil {
		return err
	}
	return s.syncFTS(ev.FileID)
}

// SetNote creates or replaces the note & tags for a file.
func (s *Store) SetNote(fileID int64, text string, tags []string) error {
	now := time.Now().UTC()
	cleanTags := normalizeTags(tags)
	_, err := s.db.Exec(`
		INSERT INTO notes (file_id, note, tags, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(file_id) DO UPDATE SET note=excluded.note, tags=excluded.tags, updated_at=excluded.updated_at`,
		fileID, strings.TrimSpace(text), strings.Join(cleanTags, ","), now)
	if err != nil {
		return err
	}
	return s.syncFTS(fileID)
}

func normalizeTags(tags []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, t := range tags {
		t = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "#"))
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// ExtractHashtags splits inline #tags from a note string if provided.
func ExtractHashtags(note string) []string {
	var tags []string
	for _, word := range strings.Fields(note) {
		if strings.HasPrefix(word, "#") && len(word) > 1 {
			t := strings.TrimRight(word[1:], ".,;:!?")
			if t != "" {
				tags = append(tags, t)
			}
		}
	}
	return normalizeTags(tags)
}

// syncFTS rebuilds the single FTS5 row for fileID.
func (s *Store) syncFTS(fileID int64) error {
	var filename string
	if err := s.db.QueryRow(`SELECT filename FROM files WHERE id=?`, fileID).Scan(&filename); err != nil {
		return err
	}
	var domains, titles []string
	rows, err := s.db.Query(`SELECT COALESCE(source_domain,''), COALESCE(page_title,'') FROM provenance_events WHERE file_id=?`, fileID)
	if err == nil {
		for rows.Next() {
			var d, t string
			if err := rows.Scan(&d, &t); err == nil {
				if d != "" {
					domains = append(domains, d)
				}
				if t != "" {
					titles = append(titles, t)
				}
			}
		}
		_ = rows.Close()
	}
	var noteText, tags string
	_ = s.db.QueryRow(`SELECT COALESCE(note,''), COALESCE(tags,'') FROM notes WHERE file_id=?`, fileID).Scan(&noteText, &tags)

	if _, err := s.db.Exec(`DELETE FROM search_fts WHERE file_id=?`, fileID); err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT INTO search_fts (file_id, filename, source_domain, page_title, note, tags)
		VALUES (?, ?, ?, ?, ?, ?)`,
		fileID, filename, strings.Join(domains, " "), strings.Join(titles, " "), noteText, strings.ReplaceAll(tags, ",", " "))
	return err
}

// GetFileByPath looks up a FileView by its path (case-insensitive on Windows).
func (s *Store) GetFileByPath(p string) (*model.FileView, error) {
	cleaned := filepath.Clean(p)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	id, err := s.findFileIDByPath(cleaned)
	if err != nil || id == 0 {
		return nil, err
	}
	return s.GetFileByID(id)
}

// GetFileByID loads a full FileView including events, note, and risk badge.
func (s *Store) GetFileByID(id int64) (*model.FileView, error) {
	var rec model.FileRecord
	var miss int
	err := s.db.QueryRow(`
		SELECT id, fingerprint, current_path, filename, file_size, COALESCE(mime_type,''), first_seen_at, last_seen_at, is_missing
		FROM files WHERE id=?`, id).Scan(
		&rec.ID, &rec.Fingerprint, &rec.CurrentPath, &rec.Filename, &rec.FileSize,
		&rec.MimeType, &rec.FirstSeenAt, &rec.LastSeenAt, &miss,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.IsMissing = miss != 0
	return s.hydrateView(rec)
}

// ListFiles returns all tracked files matching optional query and category filter.
func (s *Store) ListFiles(query, category string, limit int) ([]model.FileView, error) {
	if limit <= 0 {
		limit = 500
	}
	var ids []int64
	query = strings.TrimSpace(query)
	if query != "" {
		ftsQuery := buildFTSQuery(query)
		rows, err := s.db.Query(`
			SELECT f.id FROM search_fts s
			JOIN files f ON f.id = s.file_id
			WHERE search_fts MATCH ?
			ORDER BY bm25(search_fts), f.first_seen_at DESC
			LIMIT ?`, ftsQuery, limit)
		if err != nil {
			// Fallback to safe LIKE search if FTS query syntax was unusual.
			like := "%" + strings.ToLower(query) + "%"
			rows, err = s.db.Query(`
				SELECT DISTINCT f.id FROM files f
				LEFT JOIN provenance_events e ON e.file_id = f.id
				LEFT JOIN notes n ON n.file_id = f.id
				WHERE LOWER(f.filename) LIKE ?
				   OR LOWER(COALESCE(e.source_domain,'')) LIKE ?
				   OR LOWER(COALESCE(e.page_title,'')) LIKE ?
				   OR LOWER(COALESCE(n.note,'')) LIKE ?
				   OR LOWER(COALESCE(n.tags,'')) LIKE ?
				ORDER BY f.first_seen_at DESC
				LIMIT ?`, like, like, like, like, like, limit)
			if err != nil {
				return nil, err
			}
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err == nil {
				ids = append(ids, id)
			}
		}
		_ = rows.Close()
	} else {
		rows, err := s.db.Query(`SELECT id FROM files ORDER BY first_seen_at DESC LIMIT ?`, limit)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err == nil {
				ids = append(ids, id)
			}
		}
		_ = rows.Close()
	}

	out := make([]model.FileView, 0, len(ids))
	for _, id := range ids {
		v, err := s.GetFileByID(id)
		if err != nil || v == nil {
			continue
		}
		if category != "" && category != "all" {
			switch category {
			case "missing_origin":
				if v.BestEvent != nil && v.BestEvent.SourceDomain != "" {
					continue
				}
			case "forgotten":
				if v.Note != nil || v.File.IsMissing {
					continue
				}
				if time.Since(v.File.LastSeenAt) < 30*24*time.Hour {
					continue
				}
			default:
				if v.Category != category {
					continue
				}
			}
		}
		out = append(out, *v)
	}
	return out, nil
}

// Search performs a full-text search using FTS5.
func (s *Store) Search(query string, limit int) ([]model.FileView, error) {
	return s.ListFiles(query, "", limit)
}

func buildFTSQuery(raw string) string {
	tokens := strings.Fields(raw)
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		tok = strings.ReplaceAll(tok, `"`, "")
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		parts = append(parts, `"`+tok+`"*`)
	}
	return strings.Join(parts, " AND ")
}

// Forgot returns old (>= days) unannotated files still present on disk, grouped by origin domain.
// It is strictly read-only and never deletes or moves files.
func (s *Store) Forgot(days int) ([]model.ForgotGroup, error) {
	if days < 0 {
		days = 30
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	all, err := s.ListFiles("", "", 2000)
	if err != nil {
		return nil, err
	}
	groups := make(map[string]*model.ForgotGroup)
	for _, v := range all {
		if v.File.IsMissing || v.Note != nil {
			continue
		}
		refTime := v.File.FirstSeenAt
		if v.BestEvent != nil && !v.BestEvent.RecordedAt.IsZero() && v.BestEvent.RecordedAt.Before(refTime) {
			refTime = v.BestEvent.RecordedAt
		}
		if refTime.After(cutoff) {
			continue
		}
		domain := "unknown"
		if v.BestEvent != nil && v.BestEvent.SourceDomain != "" {
			domain = v.BestEvent.SourceDomain
		}
		g, ok := groups[domain]
		if !ok {
			g = &model.ForgotGroup{Domain: domain}
			groups[domain] = g
		}
		g.Count++
		g.TotalSize += v.File.FileSize
		g.Files = append(g.Files, v)
	}
	out := make([]model.ForgotGroup, 0, len(groups))
	for _, g := range groups {
		sort.Slice(g.Files, func(i, j int) bool {
			return g.Files[i].File.FileSize > g.Files[j].File.FileSize
		})
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].TotalSize > out[j].TotalSize
	})
	return out, nil
}

// WatchRoots returns all configured watch root directories.
func (s *Store) WatchRoots() ([]string, error) {
	rows, err := s.db.Query(`SELECT path FROM watch_roots WHERE enabled=1 ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var roots []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err == nil {
			roots = append(roots, p)
		}
	}
	return roots, rows.Err()
}

// AddWatchRoot adds or enables a watch root directory.
func (s *Store) AddWatchRoot(path string) error {
	cleaned := filepath.Clean(path)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	_, err := s.db.Exec(`
		INSERT INTO watch_roots (path, enabled, added_at) VALUES (?, 1, ?)
		ON CONFLICT(path) DO UPDATE SET enabled=1`,
		cleaned, time.Now().UTC())
	return err
}

// Stats returns lightweight summary metrics for the UI privacy banner.
func (s *Store) Stats() (model.Stats, error) {
	var st model.Stats
	st.DBPath = s.dbPath
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(file_size),0) FROM files WHERE is_missing=0`).Scan(&st.TotalFiles, &st.TotalSize)
	_ = s.db.QueryRow(`SELECT COUNT(DISTINCT file_id) FROM provenance_events WHERE COALESCE(source_domain,'') != ''`).Scan(&st.WithOrigin)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM notes`).Scan(&st.WithNote)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM watch_roots WHERE enabled=1`).Scan(&st.WatchedRoots)
	if info, err := os.Stat(s.dbPath); err == nil {
		st.DBSizeBytes = info.Size()
	}
	// Include WAL size if present.
	if info, err := os.Stat(s.dbPath + "-wal"); err == nil {
		st.DBSizeBytes += info.Size()
	}
	return st, nil
}

// hydrateView loads events, note, category, best event, and deterministic risk badge.
func (s *Store) hydrateView(rec model.FileRecord) (*model.FileView, error) {
	rows, err := s.db.Query(`
		SELECT id, file_id, source_layer, COALESCE(host_url,''), COALESCE(referrer_url,''),
		       COALESCE(source_domain,''), COALESCE(source_app,''), COALESCE(page_title,''),
		       zone_id, recorded_at, confidence
		FROM provenance_events
		WHERE file_id=?
		ORDER BY confidence DESC, recorded_at DESC`, rec.ID)
	if err != nil {
		return nil, err
	}
	var events []model.ProvenanceEvent
	for rows.Next() {
		var ev model.ProvenanceEvent
		var zone sql.NullInt64
		if err := rows.Scan(
			&ev.ID, &ev.FileID, &ev.SourceLayer, &ev.HostURL, &ev.ReferrerURL,
			&ev.SourceDomain, &ev.SourceApp, &ev.PageTitle, &zone, &ev.RecordedAt, &ev.Confidence,
		); err == nil {
			if zone.Valid {
				z := int(zone.Int64)
				ev.ZoneID = &z
			}
			events = append(events, ev)
		}
	}
	_ = rows.Close()

	var note *model.Note
	var noteText, tagsStr string
	var pinned int
	var updatedAt time.Time
	err = s.db.QueryRow(`SELECT note, COALESCE(tags,''), pinned, updated_at FROM notes WHERE file_id=?`, rec.ID).
		Scan(&noteText, &tagsStr, &pinned, &updatedAt)
	if err == nil {
		var tags []string
		if tagsStr != "" {
			for _, t := range strings.Split(tagsStr, ",") {
				if t = strings.TrimSpace(t); t != "" {
					tags = append(tags, t)
				}
			}
		}
		note = &model.Note{
			FileID:    rec.ID,
			Text:      noteText,
			Tags:      tags,
			Pinned:    pinned != 0,
			UpdatedAt: updatedAt,
		}
	}

	best := pickBestEvent(events)
	layers := summarizeLayers(events)
	return &model.FileView{
		File:          rec,
		BestEvent:     best,
		Events:        events,
		Note:          note,
		Risk:          sanitize.EvaluateRisk(rec.Filename, best),
		Category:      model.FileCategory(rec.Filename),
		LayersSummary: layers,
	}, nil
}

func pickBestEvent(events []model.ProvenanceEvent) *model.ProvenanceEvent {
	if len(events) == 0 {
		return nil
	}
	// Prefer highest-confidence event with a domain or URL, merging missing page_title/source_app/zone_id from siblings.
	var primary model.ProvenanceEvent
	picked := false
	for _, ev := range events {
		if ev.SourceLayer == "rename" {
			continue
		}
		if !picked {
			primary = ev
			picked = true
			continue
		}
		if primary.SourceDomain == "" && ev.SourceDomain != "" {
			primary = ev
		}
	}
	if !picked {
		primary = events[0]
	}
	// Enrich missing fields from lower-ranked events (e.g. browser_db title + zone_id ZoneID).
	for _, ev := range events {
		if primary.PageTitle == "" && ev.PageTitle != "" && ev.SourceLayer != "rename" {
			primary.PageTitle = ev.PageTitle
		}
		if primary.SourceApp == "" && ev.SourceApp != "" && ev.SourceApp != "wherefrom" {
			primary.SourceApp = ev.SourceApp
		}
		if primary.ZoneID == nil && ev.ZoneID != nil {
			primary.ZoneID = ev.ZoneID
		}
		if primary.HostURL == "" && ev.HostURL != "" {
			primary.HostURL = ev.HostURL
		}
		if primary.ReferrerURL == "" && ev.ReferrerURL != "" {
			primary.ReferrerURL = ev.ReferrerURL
		}
		if primary.SourceDomain == "" && ev.SourceDomain != "" {
			primary.SourceDomain = ev.SourceDomain
		}
	}
	return &primary
}

func summarizeLayers(events []model.ProvenanceEvent) string {
	seen := make(map[string]bool)
	var out []string
	for _, ev := range events {
		if !seen[ev.SourceLayer] {
			seen[ev.SourceLayer] = true
			out = append(out, ev.SourceLayer)
		}
	}
	return strings.Join(out, " + ")
}
