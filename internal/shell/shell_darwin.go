//go:build darwin

package shell

import (
	"fmt"
	"os"
	"path/filepath"
)

func launchAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", "io.wherefrom.watch.plist"), nil
}

// InstallContextMenu returns instructions for adding a macOS Finder Quick Action.
func InstallContextMenu(exePath string) (Status, error) {
	detail := fmt.Sprintf(
		"On macOS, open Automator -> Quick Action -> set 'Workflow receives current files or folders in Finder' -> add 'Run Shell Script' with: %q \"$1\" (Pass input: as arguments), save as 'Where is this from?'.",
		exePath,
	)
	return Status{
		Supported: true,
		Installed: false,
		Target:    "~/Library/Services",
		Detail:    detail,
	}, nil
}

// UninstallContextMenu points to the Quick Action directory on macOS.
func UninstallContextMenu() (Status, error) {
	return Status{
		Supported: true,
		Installed: false,
		Target:    "~/Library/Services",
		Detail:    "Remove the 'Where is this from?' workflow from ~/Library/Services.",
	}, nil
}

// ContextMenuStatus reports macOS Quick Action location.
func ContextMenuStatus() Status {
	return Status{
		Supported: true,
		Installed: false,
		Target:    "~/Library/Services",
		Detail:    "Managed via Finder Quick Actions / Automator.",
	}
}

// EnableAutostart writes a LaunchAgent plist for `wherefrom watch --quiet`.
func EnableAutostart(exePath string) (Status, error) {
	p, err := launchAgentPath()
	if err != nil {
		return Status{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return Status{}, err
	}
	if err := os.WriteFile(p, []byte(FormatLaunchAgentPlist(exePath)), 0o600); err != nil {
		return Status{}, err
	}
	return Status{
		Supported: true,
		Installed: true,
		Target:    p,
		Detail:    fmt.Sprintf("Wrote LaunchAgent plist. Load now with: launchctl load %q", p),
	}, nil
}

// DisableAutostart deletes the LaunchAgent plist.
func DisableAutostart() (Status, error) {
	p, err := launchAgentPath()
	if err != nil {
		return Status{}, err
	}
	_ = os.Remove(p)
	return Status{
		Supported: true,
		Installed: false,
		Target:    p,
		Detail:    fmt.Sprintf("Removed LaunchAgent plist. Unload if running with: launchctl unload %q", p),
	}, nil
}

// AutostartStatus checks whether the LaunchAgent plist exists.
func AutostartStatus() Status {
	p, err := launchAgentPath()
	if err != nil {
		return Status{Supported: true}
	}
	_, statErr := os.Stat(p)
	return Status{
		Supported: true,
		Installed: statErr == nil,
		Target:    p,
	}
}
