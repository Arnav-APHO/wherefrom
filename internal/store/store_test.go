package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wherefrom/wherefrom/internal/model"
)

func TestStoreRenameSearchForgot(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "wherefrom.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	oldPath := filepath.Join(dir, "orig.pdf")
	newPath := filepath.Join(dir, "tax_laptop_2026.pdf")
	if err := os.WriteFile(newPath, []byte("pdf-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	oldTime := time.Now().UTC().Add(-45 * 24 * time.Hour)
	res1, err := st.UpsertFile(model.FileRecord{
		Fingerprint: "9:abc123",
		CurrentPath: oldPath,
		Filename:    "orig.pdf",
		FileSize:    9,
		FirstSeenAt: oldTime,
		LastSeenAt:  oldTime,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = st.AddEvent(model.ProvenanceEvent{
		FileID:       res1.FileID,
		SourceLayer:  "zone_id",
		HostURL:      "https://github.com/org/repo/orig.pdf",
		SourceDomain: "github.com",
		SourceApp:    "Chrome",
		PageTitle:    "Release Notes",
		RecordedAt:   oldTime,
		Confidence:   90,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate old file gone and new file appearing with same fingerprint.
	res2, err := st.UpsertFile(model.FileRecord{
		Fingerprint: "9:abc123",
		CurrentPath: newPath,
		Filename:    "tax_laptop_2026.pdf",
		FileSize:    9,
		FirstSeenAt: oldTime,
		LastSeenAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res2.Renamed || res2.FileID != res1.FileID {
		t.Fatalf("expected rename link to file %d, got %+v", res1.FileID, res2)
	}

	// Forgot should include this 45-day-old unannotated file.
	groups, err := st.Forgot(30)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Domain != "github.com" || groups[0].Count != 1 {
		t.Fatalf("unexpected forgot groups: %+v", groups)
	}

	// Attach note with inline hashtag -> disappears from Forgot, searchable via FTS5.
	tags := ExtractHashtags("Laptop invoice for taxes #taxes #keep")
	if err := st.SetNote(res1.FileID, "Laptop invoice for taxes #taxes #keep", tags); err != nil {
		t.Fatal(err)
	}
	groupsAfter, err := st.Forgot(30)
	if err != nil {
		t.Fatal(err)
	}
	if len(groupsAfter) != 0 {
		t.Fatalf("expected annotated file excluded from forgot, got %+v", groupsAfter)
	}

	for _, q := range []string{"github", "tax_laptop", "Release", "taxes", "invoice"} {
		hits, err := st.Search(q, 10)
		if err != nil {
			t.Fatalf("search %q error: %v", q, err)
		}
		if len(hits) != 1 || hits[0].File.ID != res1.FileID {
			t.Fatalf("search %q expected 1 hit for id %d, got %d", q, res1.FileID, len(hits))
		}
	}
}
