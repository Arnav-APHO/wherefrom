package browsers

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestReadChromiumDBAndMatch(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "History")
	targetFile := filepath.Join(dir, "invoice_2026.pdf")

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE downloads (
			id INTEGER PRIMARY KEY,
			current_path TEXT, target_path TEXT,
			start_time INTEGER, end_time INTEGER,
			received_bytes INTEGER, total_bytes INTEGER,
			tab_url TEXT, referrer TEXT, mime_type TEXT
		);
		CREATE TABLE downloads_url_chains (id INTEGER, chain_index INTEGER, url TEXT);
		CREATE TABLE urls (url TEXT, title TEXT);
	`)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	chromeMicros := (now.Unix() + chromiumEpochOffset) * 1_000_000
	_, err = db.Exec(`INSERT INTO downloads VALUES (1, ?, ?, ?, ?, 4096, 4096, 'https://billing.example.com/invoices', 'https://billing.example.com/', 'application/pdf')`,
		targetFile, targetFile, chromeMicros, chromeMicros)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO downloads_url_chains VALUES (1, 0, 'https://billing.example.com/api/dl/invoice_2026.pdf?token=leak')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO urls VALUES ('https://billing.example.com/invoices', 'Billing Portal — Invoice 2026')`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	entries, err := ReadChromiumDB(dbPath, "Chrome")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	idx := NewIndex(entries)
	got, conf, ok := idx.Match(targetFile, 4096, now)
	if !ok || conf < 90 {
		t.Fatalf("expected high-confidence path match, got ok=%v conf=%d", ok, conf)
	}
	ev := got.ToEvent(1, conf, false)
	if ev.SourceApp != "Chrome" || ev.SourceDomain != "billing.example.com" || ev.PageTitle != "Billing Portal — Invoice 2026" {
		t.Fatalf("unexpected event: %+v", ev)
	}
	if strings.Contains(ev.HostURL, "token=leak") {
		t.Fatalf("expected token scrubbed from URL, got %q", ev.HostURL)
	}

	// Moved file still matches via filename + size.
	movedPath := filepath.Join(dir, "elsewhere", "invoice_2026.pdf")
	_, conf2, ok2 := idx.Match(movedPath, 4096, now.Add(24*time.Hour))
	if !ok2 || conf2 < 80 {
		t.Fatalf("expected filename+size match for moved file, got ok=%v conf=%d", ok2, conf2)
	}
}

func TestReadFirefoxDB(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "places.sqlite")
	targetFile := filepath.Join(dir, "archive.tar.gz")

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE moz_places (id INTEGER PRIMARY KEY, url TEXT, title TEXT);
		CREATE TABLE moz_anno_attributes (id INTEGER PRIMARY KEY, name TEXT);
		CREATE TABLE moz_annos (place_id INTEGER, anno_attribute_id INTEGER, content TEXT, dateAdded INTEGER);
		INSERT INTO moz_anno_attributes VALUES (1, 'downloads/destinationFileURI');
		INSERT INTO moz_anno_attributes VALUES (2, 'downloads/metaData');
		INSERT INTO moz_places VALUES (10, 'https://releases.example.org/archive.tar.gz?sig=secret', 'Release Archive');
	`)
	if err != nil {
		t.Fatal(err)
	}

	slash := filepath.ToSlash(targetFile)
	if runtime.GOOS == "windows" && !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	destURI := (&url.URL{Scheme: "file", Path: slash}).String()
	now := time.Now().UTC().Truncate(time.Second)
	metaJSON, _ := json.Marshal(map[string]any{
		"state":    1,
		"endTime":  now.UnixMilli(),
		"fileSize": 12345,
	})
	_, err = db.Exec(`INSERT INTO moz_annos VALUES (10, 1, ?, ?)`, destURI, now.UnixMicro())
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO moz_annos VALUES (10, 2, ?, ?)`, string(metaJSON), now.UnixMicro())
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	entries, err := ReadFirefoxDB(dbPath, "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if entries[0].FileSize != 12345 || entries[0].PageTitle != "Release Archive" {
		t.Fatalf("unexpected firefox entry: %+v", entries[0])
	}
	if _, err := os.Stat(targetFile); err == nil {
		t.Fatal("target file shouldn't have been created")
	}
	idx := NewIndex(entries)
	matched, conf, ok := idx.Match(targetFile, 12345, now)
	if !ok || conf < 90 {
		t.Fatalf("expected firefox path match, got ok=%v conf=%d", ok, conf)
	}
	ev := matched.ToEvent(1, conf, false)
	if ev.SourceDomain != "releases.example.org" || strings.Contains(ev.HostURL, "sig=secret") {
		t.Fatalf("unexpected firefox event: %+v", ev)
	}
}
