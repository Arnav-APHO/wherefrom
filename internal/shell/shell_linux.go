//go:build linux

package shell

import (
	"os"
	"path/filepath"
)

func xdgConfigHome() (string, error) {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return x, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

func xdgDataHome() (string, error) {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return x, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share"), nil
}

func contextDesktopPath() (string, error) {
	base, err := xdgDataHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "kio", "servicemenus", "wherefrom.desktop"), nil
}

func autostartDesktopPath() (string, error) {
	base, err := xdgConfigHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "autostart", "wherefrom.desktop"), nil
}

// InstallContextMenu installs a user-level .desktop service menu entry (KDE/Dolphin).
func InstallContextMenu(exePath string) (Status, error) {
	p, err := contextDesktopPath()
	if err != nil {
		return Status{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return Status{}, err
	}
	if err := os.WriteFile(p, []byte(FormatContextMenuDesktop(exePath)), 0o700); err != nil {
		return Status{}, err
	}
	return Status{
		Supported: true,
		Installed: true,
		Target:    p,
		Detail:    "Installed KDE/Dolphin service menu action ('Where is this from?').",
	}, nil
}

// UninstallContextMenu removes the user-level .desktop service menu entry.
func UninstallContextMenu() (Status, error) {
	p, err := contextDesktopPath()
	if err != nil {
		return Status{}, err
	}
	_ = os.Remove(p)
	return Status{
		Supported: true,
		Installed: false,
		Target:    p,
		Detail:    "Removed Linux context menu entry.",
	}, nil
}

// ContextMenuStatus reports whether the .desktop service menu exists.
func ContextMenuStatus() Status {
	p, err := contextDesktopPath()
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

// EnableAutostart writes ~/.config/autostart/wherefrom.desktop.
func EnableAutostart(exePath string) (Status, error) {
	p, err := autostartDesktopPath()
	if err != nil {
		return Status{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return Status{}, err
	}
	if err := os.WriteFile(p, []byte(FormatAutostartDesktop(exePath)), 0o600); err != nil {
		return Status{}, err
	}
	return Status{
		Supported: true,
		Installed: true,
		Target:    p,
		Detail:    "Enabled opt-in XDG autostart entry for `wherefrom watch --quiet`.",
	}, nil
}

// DisableAutostart deletes ~/.config/autostart/wherefrom.desktop.
func DisableAutostart() (Status, error) {
	p, err := autostartDesktopPath()
	if err != nil {
		return Status{}, err
	}
	_ = os.Remove(p)
	return Status{
		Supported: true,
		Installed: false,
		Target:    p,
		Detail:    "Removed XDG autostart entry.",
	}, nil
}

// AutostartStatus reports whether ~/.config/autostart/wherefrom.desktop exists.
func AutostartStatus() Status {
	p, err := autostartDesktopPath()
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
