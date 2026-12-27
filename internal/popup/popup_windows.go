//go:build windows

package popup

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/wherefrom/wherefrom/internal/assets"
	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/sanitize"
)

//go:embed popup.ps1
var popupPS1 []byte

type payload struct {
	ExePath      string `json:"exe_path"`
	IconPath     string `json:"icon_path"`
	LogoPath     string `json:"logo_path"`
	Filename     string `json:"filename"`
	FilePath     string `json:"file_path"`
	FileSize     string `json:"file_size"`
	Domain       string `json:"domain"`
	ServiceLabel string `json:"service_label"`
	PageTitle    string `json:"page_title"`
	App          string `json:"app"`
	Confidence   string `json:"confidence"`
	Layers       string `json:"layers"`
	Downloaded   string `json:"downloaded"`
	DownloadedAt string `json:"downloaded_at"`
	HostURL      string `json:"host_url"`
	ReferrerURL  string `json:"referrer_url"`
	OpenURL      string `json:"open_url"`
	SafetyLevel  string `json:"safety_level"`
	SafetyReason string `json:"safety_reason"`
	Note         string `json:"note"`
	HasOrigin    bool   `json:"has_origin"`
}

// Show displays a native Windows WPF popup dialog with a clean summary and an
// Expand details toggle (plus Copy URL, Open source, inline note save, and logo).
func Show(v *model.FileView, exePath string) error {
	if v == nil {
		return fmt.Errorf("no file record")
	}

	tmpDir, err := os.MkdirTemp("", "wherefrom-popup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	iconPath := filepath.Join(tmpDir, "wherefrom.ico")
	logoPath := filepath.Join(tmpDir, "wherefrom.png")
	_ = os.WriteFile(iconPath, assets.IconICO(), 0o600)
	_ = os.WriteFile(logoPath, assets.LogoPNG(), 0o600)

	p := buildPayload(v, exePath, iconPath, logoPath)
	jsonPath := filepath.Join(tmpDir, "data.json")
	rawJSON, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.WriteFile(jsonPath, rawJSON, 0o600); err != nil {
		return err
	}

	scriptPath := filepath.Join(tmpDir, "popup.ps1")
	if err := os.WriteFile(scriptPath, popupPS1, 0o600); err != nil {
		return err
	}

	cmd := exec.Command("powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-Sta",
		"-WindowStyle", "Hidden",
		"-ExecutionPolicy", "Bypass",
		"-File", scriptPath,
	)
	cmd.Env = append(os.Environ(), "WF_POPUP_JSON="+jsonPath)
	// CREATE_NO_WINDOW prevents PowerShell from flashing a console window.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	return cmd.Run()
}

func buildPayload(v *model.FileView, exePath, iconPath, logoPath string) payload {
	p := payload{
		ExePath:  exePath,
		IconPath: iconPath,
		LogoPath: logoPath,
		Filename: v.File.Filename,
		FilePath: v.File.CurrentPath,
		FileSize: fmtBytes(v.File.FileSize),
	}
	if v.Risk.Level != "" && v.Risk.Level != "none" {
		p.SafetyLevel = v.Risk.Level
		p.SafetyReason = v.Risk.Reason
	}
	if v.Note != nil {
		p.Note = v.Note.Text
	}
	if ev := v.BestEvent; ev != nil && (ev.SourceDomain != "" || ev.HostURL != "") {
		p.HasOrigin = true
		p.Domain = ev.SourceDomain
		if p.Domain == "" {
			p.Domain = "Unknown domain"
		}
		p.ServiceLabel = sanitize.KnownServiceLabel(ev.SourceDomain)
		p.PageTitle = strings.TrimSpace(ev.PageTitle)
		p.App = ev.SourceApp
		if p.App == "" {
			p.App = "OS metadata"
		}
		p.Confidence = fmt.Sprintf("%s (%d%%)", confLabel(ev.Confidence), ev.Confidence)
		p.Layers = v.LayersSummary
		if p.Layers == "" {
			p.Layers = ev.SourceLayer
		}
		ts := ev.RecordedAt.Local()
		p.Downloaded = relTime(ts)
		p.DownloadedAt = ts.Format("2006-01-02 15:04")
		p.HostURL = ev.HostURL
		if ev.ReferrerURL != "" && ev.ReferrerURL != ev.HostURL {
			p.ReferrerURL = ev.ReferrerURL
		}
		for _, cand := range []string{ev.ReferrerURL, ev.HostURL} {
			lc := strings.ToLower(cand)
			if strings.HasPrefix(lc, "https://") || strings.HasPrefix(lc, "http://") {
				p.OpenURL = cand
				break
			}
		}
	} else {
		p.Domain = "Unknown origin"
		if v.BestEvent != nil && v.BestEvent.ZoneID != nil {
			p.Layers = fmt.Sprintf("ZoneId=%d", *v.BestEvent.ZoneID)
		} else {
			p.Layers = "No OS or browser metadata"
		}
	}
	return p
}

func fmtBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	val := float64(n) / 1024.0
	i := 0
	for val >= 1024.0 && i < len(units)-1 {
		val /= 1024.0
		i++
	}
	if val >= 10 {
		return fmt.Sprintf("%.0f %s", val, units[i])
	}
	return fmt.Sprintf("%.1f %s", val, units[i])
}

func confLabel(c int) string {
	switch {
	case c >= 80:
		return "high"
	case c >= 50:
		return "medium"
	default:
		return "low"
	}
}

func relTime(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	d := time.Since(t)
	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d hr ago", int(d.Hours()))
	}
	days := int(d.Hours() / 24)
	if days == 1 {
		return "1 day ago"
	}
	if days < 30 {
		return fmt.Sprintf("%d days ago", days)
	}
	months := days / 30
	if months < 12 {
		return fmt.Sprintf("%d mo ago", months)
	}
	return fmt.Sprintf("%d yr ago", months/12)
}
