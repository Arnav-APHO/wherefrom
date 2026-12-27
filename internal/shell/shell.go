package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Status describes whether an OS integration is installed/enabled.
type Status struct {
	Supported bool   `json:"supported"`
	Installed bool   `json:"installed"`
	Target    string `json:"target,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// ExecutablePath returns the absolute path of the running wherefrom binary.
func ExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Abs(exe)
}

// FormatLaunchAgentPlist builds a macOS LaunchAgent plist for `wherefrom watch --quiet`.
func FormatLaunchAgentPlist(exePath string) string {
	esc := xmlEscape(exePath)
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>io.wherefrom.watch</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>watch</string>
    <string>--quiet</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <false/>
</dict>
</plist>
`, esc)
}

// FormatAutostartDesktop builds an XDG autostart .desktop entry for Linux.
func FormatAutostartDesktop(exePath string) string {
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=wherefrom watcher
Comment=Local-first file provenance tracker
Exec="%s" watch --quiet
Terminal=false
X-GNOME-Autostart-enabled=true
`, desktopEscape(exePath))
}

// FormatContextMenuDesktop builds a KDE/Dolphin service menu entry for Linux.
func FormatContextMenuDesktop(exePath string) string {
	return fmt.Sprintf(`[Desktop Entry]
Type=Service
MimeType=all/allfiles;
Actions=WhereFromInspect;

[Desktop Action WhereFromInspect]
Name=Where is this from?
Icon=dialog-information
Exec=sh -c '"%s" "$1"; echo; printf "Press Enter to close..."; read _' sh %%f
`, desktopEscape(exePath))
}

// FormatWindowsContextCommand returns the HKCU shell command string that opens
// the native popup window silently (no flashing console/PowerShell window).
func FormatWindowsContextCommand(exePath string) string {
	return fmt.Sprintf(`conhost.exe --headless "%s" popup "%%1"`, exePath)
}

// FormatWindowsAutostartCommand returns the HKCU Run value for the quiet watcher.
func FormatWindowsAutostartCommand(exePath string) string {
	return fmt.Sprintf(`"%s" watch --quiet`, exePath)
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func desktopEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`)
}
