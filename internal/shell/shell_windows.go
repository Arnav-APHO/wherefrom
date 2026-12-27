//go:build windows

package shell

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/wherefrom/wherefrom/internal/assets"
)

const (
	winContextKey    = `HKCU\Software\Classes\*\shell\wherefrom`
	winContextCmdKey = `HKCU\Software\Classes\*\shell\wherefrom\command`
	winRunKey        = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	winRunValueName  = `wherefrom`
)

// InstallContextMenu adds a per-user Explorer right-click entry (no admin required)
// complete with the wherefrom icon and native popup command.
func InstallContextMenu(exePath string) (Status, error) {
	if err := regAdd(winContextKey, "", "Where is this from?"); err != nil {
		return Status{}, err
	}
	iconPath := filepath.Join(filepath.Dir(exePath), "wherefrom.ico")
	if err := os.WriteFile(iconPath, assets.IconICO(), 0o600); err == nil {
		_ = regAdd(winContextKey, "Icon", iconPath)
	}
	cmdVal := FormatWindowsContextCommand(exePath)
	if err := regAdd(winContextCmdKey, "", cmdVal); err != nil {
		return Status{}, err
	}
	return Status{
		Supported: true,
		Installed: true,
		Target:    winContextKey,
		Detail:    `Added per-user Explorer context menu ("Where is this from?") with icon and popup window — no admin rights needed.`,
	}, nil
}

// UninstallContextMenu removes the per-user Explorer right-click entry.
func UninstallContextMenu() (Status, error) {
	_ = exec.Command("reg.exe", "delete", winContextKey, "/f").Run()
	return Status{
		Supported: true,
		Installed: false,
		Target:    winContextKey,
		Detail:    "Removed Explorer context menu entry.",
	}, nil
}

// ContextMenuStatus reports whether the Explorer context menu entry exists.
func ContextMenuStatus() Status {
	err := exec.Command("reg.exe", "query", winContextCmdKey, "/ve").Run()
	return Status{
		Supported: true,
		Installed: err == nil,
		Target:    winContextKey,
	}
}

// EnableAutostart adds a per-user HKCU Run entry for `wherefrom watch --quiet`.
func EnableAutostart(exePath string) (Status, error) {
	val := FormatWindowsAutostartCommand(exePath)
	if err := regAdd(winRunKey, winRunValueName, val); err != nil {
		return Status{}, err
	}
	return Status{
		Supported: true,
		Installed: true,
		Target:    winRunKey + `\` + winRunValueName,
		Detail:    "Enabled opt-in background watcher on Windows sign-in.",
	}, nil
}

// DisableAutostart removes the per-user HKCU Run entry.
func DisableAutostart() (Status, error) {
	_ = exec.Command("reg.exe", "delete", winRunKey, "/v", winRunValueName, "/f").Run()
	return Status{
		Supported: true,
		Installed: false,
		Target:    winRunKey + `\` + winRunValueName,
		Detail:    "Disabled background watcher autostart.",
	}, nil
}

// AutostartStatus reports whether the HKCU Run entry exists.
func AutostartStatus() Status {
	err := exec.Command("reg.exe", "query", winRunKey, "/v", winRunValueName).Run()
	return Status{
		Supported: true,
		Installed: err == nil,
		Target:    winRunKey + `\` + winRunValueName,
	}
}

func regAdd(key, valueName, data string) error {
	var args []string
	if valueName == "" {
		args = []string{"add", key, "/ve", "/t", "REG_SZ", "/d", data, "/f"}
	} else {
		args = []string{"add", key, "/v", valueName, "/t", "REG_SZ", "/d", data, "/f"}
	}
	out, err := exec.Command("reg.exe", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg add failed: %w (%s)", err, string(out))
	}
	return nil
}
