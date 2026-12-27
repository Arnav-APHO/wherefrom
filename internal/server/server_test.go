package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/store"
)

func TestServerSecurityAndAPI(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "wherefrom.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sample := filepath.Join(dir, "doc.pdf")
	_ = os.WriteFile(sample, []byte("pdf"), 0o600)
	res, err := st.UpsertFile(model.FileRecord{
		Fingerprint: "3:abc",
		CurrentPath: sample,
		Filename:    "doc.pdf",
		FileSize:    3,
		FirstSeenAt: time.Now().UTC(),
		LastSeenAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}

	tok := "0123456789abcdef0123456789abcdef"
	srv := New(st, nil, tok)
	h := srv.Handler(47821)

	// 1. Index injects token and sets strict CSP.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:47821/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("missing strict CSP: %q", rec.Header().Get("Content-Security-Policy"))
	}
	if !strings.Contains(rec.Body.String(), tok) {
		t.Fatal("expected token injected into meta tag")
	}

	// 2. Reject wrong Host (DNS rebinding protection).
	badHost := httptest.NewRequest(http.MethodGet, "http://evil.com/api/files", nil)
	badHost.Header.Set("X-Wherefrom-Token", tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, badHost)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad host, got %d", rec.Code)
	}

	// 3. Reject missing token.
	noTok := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:47821/api/files", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, noTok)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 4. Reject foreign Origin even with valid token.
	badOrig := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:47821/api/files", nil)
	badOrig.Header.Set("X-Wherefrom-Token", tok)
	badOrig.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, badOrig)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad origin, got %d", rec.Code)
	}

	// 5. PUT note succeeds with valid token & matching Origin.
	noteURL := "http://127.0.0.1:47821/api/files/" + strconv.FormatInt(res.FileID, 10) + "/note"
	putReq := httptest.NewRequest(http.MethodPut, noteURL, bytes.NewBufferString(`{"note":"receipt #taxes"}`))
	putReq.Header.Set("X-Wherefrom-Token", tok)
	putReq.Header.Set("Origin", "http://127.0.0.1:47821")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, putReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT note status = %d body=%s", rec.Code, rec.Body.String())
	}
	var updated model.FileView
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Note == nil || updated.Note.Text != "receipt #taxes" {
		t.Fatalf("unexpected note response: %+v", updated.Note)
	}

	// 6. Trash refuses without explicit confirm:true.
	trashURL := "http://127.0.0.1:47821/api/files/" + strconv.FormatInt(res.FileID, 10) + "/trash"
	trashReq := httptest.NewRequest(http.MethodPost, trashURL, bytes.NewBufferString(`{"confirm":false}`))
	trashReq.Header.Set("X-Wherefrom-Token", tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, trashReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when confirm=false, got %d", rec.Code)
	}

	// 7. Extension endpoint allows chrome-extension:// origin with valid token and scrubs URLs.
	extFile := filepath.Join(dir, "ext_download.pdf")
	_ = os.WriteFile(extFile, []byte("ext-pdf"), 0o600)
	payload, _ := json.Marshal(map[string]any{
		"path":         extFile,
		"host_url":     "https://docs.example.org/guide.pdf?token=secret999&utm_source=web",
		"referrer_url": "https://docs.example.org/guides",
		"page_title":   "Official User Guide",
		"source_app":   "Chrome",
	})
	extReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:47821/api/extension/event", bytes.NewReader(payload))
	extReq.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	extReq.Header.Set("X-Wherefrom-Token", tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, extReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("extension event status = %d body=%s", rec.Code, rec.Body.String())
	}
	vExt, err := st.GetFileByPath(extFile)
	if err != nil || vExt == nil || vExt.BestEvent == nil {
		t.Fatalf("expected extension event saved, got (%+v, %v)", vExt, err)
	}
	if vExt.BestEvent.SourceLayer != "extension" || vExt.BestEvent.PageTitle != "Official User Guide" {
		t.Fatalf("unexpected extension event: %+v", vExt.BestEvent)
	}
	if strings.Contains(vExt.BestEvent.HostURL, "token=secret999") {
		t.Fatalf("expected extension URL scrubbed, got %q", vExt.BestEvent.HostURL)
	}

	// 8. Extension endpoint rejects arbitrary web Origin even with valid token.
	evilExt := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:47821/api/extension/event", bytes.NewReader(payload))
	evilExt.Header.Set("Origin", "https://evil.example")
	evilExt.Header.Set("X-Wherefrom-Token", tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, evilExt)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for web origin on extension endpoint, got %d", rec.Code)
	}
}
