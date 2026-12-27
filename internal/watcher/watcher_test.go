package watcher

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/store"
)

func TestWatcherIgnoresPartialsAndCapturesRename(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "wherefrom.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	watchDir := filepath.Join(dir, "downloads")
	if err := os.MkdirAll(watchDir, 0o700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w := New(st, Config{
		Roots:       []string{watchDir},
		Debounce:    80 * time.Millisecond,
		SkipBrowser: true,
	})
	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx)
	}()

	time.Sleep(100 * time.Millisecond)

	// Partial download should be ignored.
	part := filepath.Join(watchDir, "big.zip.crdownload")
	if err := os.WriteFile(part, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if v, _ := st.GetFileByPath(part); v != nil {
		t.Fatal("expected partial .crdownload file to be ignored")
	}

	// Finalize download.
	finalPath := filepath.Join(watchDir, "big.zip")
	if err := os.Rename(part, finalPath); err != nil {
		t.Fatal(err)
	}
	time.Sleep(250 * time.Millisecond)

	v, err := st.GetFileByPath(finalPath)
	if err != nil || v == nil {
		t.Fatalf("expected finalized file indexed, got (%+v, %v)", v, err)
	}

	// Attach provenance event, then rename file — origin must survive.
	_ = st.AddEvent(model.ProvenanceEvent{
		FileID:       v.File.ID,
		SourceLayer:  "manual",
		SourceDomain: "example.com",
		Confidence:   100,
		RecordedAt:   time.Now().UTC(),
	})
	renamedPath := filepath.Join(watchDir, "big_renamed.zip")
	if err := os.Rename(finalPath, renamedPath); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)

	v2, err := st.GetFileByPath(renamedPath)
	if err != nil || v2 == nil {
		t.Fatalf("expected renamed file linked, got (%+v, %v)", v2, err)
	}
	if v2.File.ID != v.File.ID {
		t.Fatalf("expected same file ID after rename (%d vs %d)", v2.File.ID, v.File.ID)
	}
	if v2.BestEvent == nil || v2.BestEvent.SourceDomain != "example.com" {
		t.Fatalf("expected original domain preserved after rename, got %+v", v2.BestEvent)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not exit after cancel")
	}
}
