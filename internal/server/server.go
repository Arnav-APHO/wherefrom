package server

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/wherefrom/wherefrom/internal/fingerprint"
	"github.com/wherefrom/wherefrom/internal/inspector"
	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/sanitize"
	"github.com/wherefrom/wherefrom/internal/store"
)

//go:embed web/*
var webFS embed.FS

// Server serves the embedded local web dashboard strictly on 127.0.0.1.
type Server struct {
	store     *store.Store
	insp      *inspector.Inspector
	token     string
	port      int
	keepQuery bool
}

// LoadOrCreateToken persists a random per-install 256-bit hex token in dataDir/token.
func LoadOrCreateToken() (string, error) {
	dir, err := model.DataDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "token")
	if b, err := os.ReadFile(path); err == nil {
		tok := strings.TrimSpace(string(b))
		if len(tok) >= 32 {
			return tok, nil
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	return tok, nil
}

// New constructs a Server bound to a specific token.
func New(st *store.Store, insp *inspector.Inspector, token string) *Server {
	return &Server{
		store: st,
		insp:  insp,
		token: token,
	}
}

// SetKeepQuery controls whether query-param scrubbing is disabled on extension events.
func (s *Server) SetKeepQuery(keep bool) {
	s.keepQuery = keep
}

// ListenAndServe binds strictly to 127.0.0.1:<port> and starts serving.
// If port is 0, an ephemeral loopback port is chosen.
func (s *Server) ListenAndServe(port int, onReady func(url string)) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("http://127.0.0.1:%d", s.port)
	if onReady != nil {
		onReady(url)
	}
	srv := &http.Server{
		Handler:           s.Handler(s.port),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return srv.Serve(ln)
}

// Handler returns the http.Handler with strict CSP, Host, Origin, and token middleware.
func (s *Server) Handler(port int) http.Handler {
	s.port = port
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	fileServer := http.FileServer(http.FS(sub))

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			fileServer.ServeHTTP(w, r)
			return
		}
		raw, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "ui missing", http.StatusInternalServerError)
			return
		}
		// Inject per-install token into a meta tag (no inline script needed under strict CSP).
		html := strings.Replace(string(raw), "__WHEREFROM_TOKEN__", s.token, 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
	})

	// All /api/* endpoints require valid token + strict Origin/Host checks.
	mux.HandleFunc("GET /api/stats", s.requireAPI(s.handleStats))
	mux.HandleFunc("GET /api/files", s.requireAPI(s.handleFiles))
	mux.HandleFunc("GET /api/forgot", s.requireAPI(s.handleForgot))
	mux.HandleFunc("PUT /api/files/{id}/note", s.requireAPI(s.handleSetNote))
	mux.HandleFunc("POST /api/files/{id}/reveal", s.requireAPI(s.handleReveal))
	mux.HandleFunc("POST /api/files/{id}/trash", s.requireAPI(s.handleTrash))
	mux.HandleFunc("POST /api/scan", s.requireAPI(s.handleScan))
	mux.HandleFunc("POST /api/extension/event", s.requireExtensionAPI(s.handleExtensionEvent))

	return s.securityHeaders(s.checkHost(mux))
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) checkHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.isAllowedHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isAllowedHost(host string) bool {
	if s.port <= 0 {
		return host == "127.0.0.1" || host == "localhost"
	}
	return host == fmt.Sprintf("127.0.0.1:%d", s.port) ||
		host == fmt.Sprintf("localhost:%d", s.port)
}

func (s *Server) isAllowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	if s.port <= 0 {
		return origin == "http://127.0.0.1" || origin == "http://localhost"
	}
	return origin == fmt.Sprintf("http://127.0.0.1:%d", s.port) ||
		origin == fmt.Sprintf("http://localhost:%d", s.port)
}

func (s *Server) requireAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAllowedOrigin(r.Header.Get("Origin")) {
			writeJSONError(w, http.StatusForbidden, "origin not allowed")
			return
		}
		got := r.Header.Get("X-Wherefrom-Token")
		if len(got) == 0 || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "invalid or missing X-Wherefrom-Token")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.Stats()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	cat := r.URL.Query().Get("category")
	limit := 500
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 2000 {
			limit = n
		}
	}
	files, err := s.store.ListFiles(q, cat, limit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, files)
}

func (s *Server) handleForgot(w http.ResponseWriter, r *http.Request) {
	days := 30
	if raw := r.URL.Query().Get("days"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			days = n
		}
	}
	groups, err := s.store.Forgot(days)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

func (s *Server) handleSetNote(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	var body struct {
		Note string   `json:"note"`
		Tags []string `json:"tags"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	tags := body.Tags
	if len(tags) == 0 {
		tags = store.ExtractHashtags(body.Note)
	}
	if err := s.store.SetNote(id, body.Note, tags); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	v, err := s.store.GetFileByID(id)
	if err != nil || v == nil {
		writeJSONError(w, http.StatusNotFound, "file not found")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleReveal(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	v, err := s.store.GetFileByID(id)
	if err != nil || v == nil {
		writeJSONError(w, http.StatusNotFound, "file not found")
		return
	}
	if err := revealInFileManager(v.File.CurrentPath); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTrash(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&body); err != nil || !body.Confirm {
		writeJSONError(w, http.StatusBadRequest, "explicit confirmation required")
		return
	}
	v, err := s.store.GetFileByID(id)
	if err != nil || v == nil {
		writeJSONError(w, http.StatusNotFound, "file not found")
		return
	}
	if err := moveToTrash(v.File.CurrentPath); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.MarkMissing(v.File.CurrentPath)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) requireExtensionAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := s.isAllowedOrigin(origin) ||
			strings.HasPrefix(origin, "chrome-extension://") ||
			strings.HasPrefix(origin, "moz-extension://")
		if !allowed {
			writeJSONError(w, http.StatusForbidden, "origin not allowed")
			return
		}
		got := r.Header.Get("X-Wherefrom-Token")
		if len(got) == 0 || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "invalid or missing X-Wherefrom-Token")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleExtensionEvent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path        string `json:"path"`
		HostURL     string `json:"host_url"`
		ReferrerURL string `json:"referrer_url"`
		PageTitle   string `json:"page_title"`
		SourceApp   string `json:"source_app"`
		FileSize    int64  `json:"file_size"`
		RecordedAt  string `json:"recorded_at"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	target := strings.TrimSpace(body.Path)
	if target == "" {
		writeJSONError(w, http.StatusBadRequest, "path is required")
		return
	}
	abs, err := filepath.Abs(filepath.Clean(target))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid path")
		return
	}

	var fp string
	size := body.FileSize
	firstSeen := time.Now().UTC()
	if st, err := os.Stat(abs); err == nil && !st.IsDir() {
		size = st.Size()
		firstSeen = st.ModTime().UTC()
		if h, _, ferr := fingerprint.Compute(abs); ferr == nil {
			fp = h
		}
	}
	res, err := s.store.UpsertFile(model.FileRecord{
		Fingerprint: fp,
		CurrentPath: abs,
		Filename:    filepath.Base(abs),
		FileSize:    size,
		FirstSeenAt: firstSeen,
		LastSeenAt:  time.Now().UTC(),
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	recAt := time.Now().UTC()
	if body.RecordedAt != "" {
		if parsed, err := time.Parse(time.RFC3339, body.RecordedAt); err == nil {
			recAt = parsed.UTC()
		}
	}
	host := sanitize.ScrubURL(body.HostURL, s.keepQuery)
	ref := sanitize.ScrubURL(body.ReferrerURL, s.keepQuery)
	domain := sanitize.ExtractDomain(host, ref)
	app := strings.TrimSpace(body.SourceApp)
	if app == "" {
		app = "Browser"
	}
	err = s.store.AddEvent(model.ProvenanceEvent{
		FileID:       res.FileID,
		SourceLayer:  "extension",
		HostURL:      host,
		ReferrerURL:  ref,
		SourceDomain: domain,
		SourceApp:    app,
		PageTitle:    strings.TrimSpace(body.PageTitle),
		RecordedAt:   recAt,
		Confidence:   96,
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file_id": res.FileID})
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	if s.insp == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "scanner unavailable")
		return
	}
	var body struct {
		Dir string `json:"dir"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&body)
	var dirs []string
	if strings.TrimSpace(body.Dir) != "" {
		dirs = []string{strings.TrimSpace(body.Dir)}
	} else {
		dirs, _ = s.store.WatchRoots()
		if len(dirs) == 0 {
			dirs = model.DefaultWatchRoots()
		}
	}
	var summaries []model.ScanSummary
	for _, d := range dirs {
		if sum, err := s.insp.ScanDir(d); err == nil {
			summaries = append(summaries, sum)
		}
	}
	writeJSON(w, http.StatusOK, summaries)
}

func revealInFileManager(path string) error {
	switch runtime.GOOS {
	case "windows":
		// explorer.exe returns non-zero exit codes even on success on Windows.
		cmd := exec.Command("explorer.exe", "/select,"+filepath.Clean(path))
		_ = cmd.Start()
		return nil
	case "darwin":
		return exec.Command("open", "-R", path).Start()
	default:
		return exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}

func moveToTrash(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "windows":
		// Pass path via environment variable to avoid any shell quoting/injection risks.
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			`Add-Type -AssemblyName Microsoft.VisualBasic; [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteFile($env:WF_TRASH_PATH, 'OnlyErrorDialogs', 'SendToRecycleBin')`)
		cmd.Env = append(os.Environ(), "WF_TRASH_PATH="+filepath.Clean(path))
		return cmd.Run()
	case "darwin":
		script := `on run argv
			tell application "Finder" to delete POSIX file (item 1 of argv)
		end run`
		return exec.Command("osascript", "-e", script, "--", path).Run()
	default:
		if _, err := exec.LookPath("gio"); err == nil {
			return exec.Command("gio", "trash", path).Run()
		}
		if _, err := exec.LookPath("trash-put"); err == nil {
			return exec.Command("trash-put", path).Run()
		}
		return errors.New("no trash utility found (install gio or trash-put)")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
