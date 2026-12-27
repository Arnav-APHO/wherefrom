package browsers

import (
	"database/sql"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// chromiumEpochOffset is the number of seconds between 1601-01-01 and 1970-01-01.
const chromiumEpochOffset = 11644473600

// ReadChromiumDB safely copies a Chromium-family History SQLite DB to a temp file,
// queries downloads read-only, and immediately deletes the temp copy.
func ReadChromiumDB(srcPath, browserName string) ([]DownloadEntry, error) {
	tmpPath, cleanup, err := copyDBToTemp(srcPath)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	db, err := sql.Open("sqlite", sqliteRODSN(tmpPath))
	if err != nil {
		return nil, err
	}
	defer db.Close()

	// Check which optional tables exist so older/minimal fixtures still work.
	hasURLChains := tableExists(db, "downloads_url_chains")
	hasURLs := tableExists(db, "urls")

	var query string
	switch {
	case hasURLChains && hasURLs:
		query = `
			SELECT
				COALESCE(d.target_path, ''),
				COALESCE(d.current_path, ''),
				COALESCE(d.total_bytes, 0),
				COALESCE(d.received_bytes, 0),
				COALESCE(d.start_time, 0),
				COALESCE(d.end_time, 0),
				COALESCE(d.tab_url, ''),
				COALESCE(d.referrer, ''),
				COALESCE(d.mime_type, ''),
				COALESCE((SELECT c.url FROM downloads_url_chains c WHERE c.id = d.id ORDER BY c.chain_index DESC LIMIT 1), ''),
				COALESCE((SELECT u.title FROM urls u WHERE u.url = d.tab_url LIMIT 1), '')
			FROM downloads d`
	case hasURLChains:
		query = `
			SELECT
				COALESCE(d.target_path, ''),
				COALESCE(d.current_path, ''),
				COALESCE(d.total_bytes, 0),
				COALESCE(d.received_bytes, 0),
				COALESCE(d.start_time, 0),
				COALESCE(d.end_time, 0),
				COALESCE(d.tab_url, ''),
				COALESCE(d.referrer, ''),
				COALESCE(d.mime_type, ''),
				COALESCE((SELECT c.url FROM downloads_url_chains c WHERE c.id = d.id ORDER BY c.chain_index DESC LIMIT 1), ''),
				''
			FROM downloads d`
	default:
		query = `
			SELECT
				COALESCE(d.target_path, ''),
				COALESCE(d.current_path, ''),
				COALESCE(d.total_bytes, 0),
				COALESCE(d.received_bytes, 0),
				COALESCE(d.start_time, 0),
				COALESCE(d.end_time, 0),
				COALESCE(d.tab_url, ''),
				COALESCE(d.referrer, ''),
				COALESCE(d.mime_type, ''),
				'',
				''
			FROM downloads d`
	}

	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DownloadEntry
	for rows.Next() {
		var targetPath, currentPath, tabURL, referrer, mimeType, chainURL, pageTitle string
		var totalBytes, receivedBytes, startTime, endTime int64
		if err := rows.Scan(
			&targetPath, &currentPath, &totalBytes, &receivedBytes,
			&startTime, &endTime, &tabURL, &referrer, &mimeType, &chainURL, &pageTitle,
		); err != nil {
			continue
		}
		path := targetPath
		if path == "" {
			path = currentPath
		}
		if path == "" {
			continue
		}
		hostURL := chainURL
		if hostURL == "" || strings.HasPrefix(strings.ToLower(hostURL), "blob:") {
			if tabURL != "" {
				hostURL = tabURL
			}
		}
		refURL := referrer
		if refURL == "" {
			refURL = tabURL
		}
		size := totalBytes
		if size <= 0 {
			size = receivedBytes
		}
		ts := endTime
		if ts <= 0 {
			ts = startTime
		}
		out = append(out, DownloadEntry{
			BrowserApp:  browserName,
			TargetPath:  path,
			Filename:    filepath.Base(path),
			FileSize:    size,
			HostURL:     hostURL,
			ReferrerURL: refURL,
			PageTitle:   pageTitle,
			MimeType:    mimeType,
			DownloadAt:  chromiumTimeToTime(ts),
		})
	}
	return out, rows.Err()
}

func chromiumTimeToTime(micros int64) time.Time {
	if micros <= 0 {
		return time.Time{}
	}
	sec := micros/1_000_000 - chromiumEpochOffset
	nsec := (micros % 1_000_000) * 1000
	if sec < 0 {
		return time.Time{}
	}
	return time.Unix(sec, nsec).UTC()
}

func tableExists(db *sql.DB, name string) bool {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
	return err == nil && n > 0
}
