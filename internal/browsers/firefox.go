package browsers

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type firefoxMeta struct {
	State    int   `json:"state"`
	EndTime  int64 `json:"endTime"`  // milliseconds since Unix epoch
	FileSize int64 `json:"fileSize"` // bytes
}

// ReadFirefoxDB safely copies a Firefox places.sqlite DB to a temp file,
// reads download annotations read-only, and immediately deletes the temp copy.
func ReadFirefoxDB(srcPath, browserName string) ([]DownloadEntry, error) {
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

	if !tableExists(db, "moz_annos") || !tableExists(db, "moz_anno_attributes") || !tableExists(db, "moz_places") {
		return nil, nil
	}

	const query = `
		SELECT
			p.id,
			COALESCE(p.url, ''),
			COALESCE(p.title, ''),
			COALESCE(aa.name, ''),
			COALESCE(a.content, ''),
			COALESCE(a.dateAdded, 0)
		FROM moz_annos a
		JOIN moz_anno_attributes aa ON aa.id = a.anno_attribute_id
		JOIN moz_places p ON p.id = a.place_id
		WHERE aa.name IN ('downloads/destinationFileURI', 'downloads/metaData')
		ORDER BY p.id, a.dateAdded ASC`

	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type partial struct {
		entry DownloadEntry
	}
	byPlace := make(map[int64]*partial)

	for rows.Next() {
		var placeID, dateAdded int64
		var urlStr, title, attrName, content string
		if err := rows.Scan(&placeID, &urlStr, &title, &attrName, &content, &dateAdded); err != nil {
			continue
		}
		item, ok := byPlace[placeID]
		if !ok {
			item = &partial{
				entry: DownloadEntry{
					BrowserApp: browserName,
					HostURL:    urlStr,
					PageTitle:  title,
				},
			}
			byPlace[placeID] = item
		}
		switch attrName {
		case "downloads/destinationFileURI":
			if p := fileURIToPath(content); p != "" {
				item.entry.TargetPath = p
				item.entry.Filename = filepath.Base(p)
			}
			if item.entry.DownloadAt.IsZero() && dateAdded > 0 {
				item.entry.DownloadAt = time.UnixMicro(dateAdded).UTC()
			}
		case "downloads/metaData":
			var meta firefoxMeta
			if err := json.Unmarshal([]byte(content), &meta); err == nil {
				if meta.FileSize > 0 {
					item.entry.FileSize = meta.FileSize
				}
				if meta.EndTime > 0 {
					item.entry.DownloadAt = time.UnixMilli(meta.EndTime).UTC()
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]DownloadEntry, 0, len(byPlace))
	for _, p := range byPlace {
		if p.entry.TargetPath == "" {
			continue
		}
		out = append(out, p.entry)
	}
	return out, nil
}
