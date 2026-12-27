package shell

import (
	"strings"
	"testing"
)

func TestFormatters(t *testing.T) {
	plist := FormatLaunchAgentPlist("/usr/local/bin/wherefrom & friends")
	if !strings.Contains(plist, "io.wherefrom.watch") || !strings.Contains(plist, "&amp;") {
		t.Fatalf("unexpected plist:\n%s", plist)
	}

	auto := FormatAutostartDesktop("/usr/local/bin/wherefrom")
	if !strings.Contains(auto, `Exec="/usr/local/bin/wherefrom" watch --quiet`) {
		t.Fatalf("unexpected autostart desktop:\n%s", auto)
	}

	ctx := FormatContextMenuDesktop("/usr/local/bin/wherefrom")
	if !strings.Contains(ctx, "Where is this from?") {
		t.Fatalf("unexpected context menu desktop:\n%s", ctx)
	}

	winCmd := FormatWindowsContextCommand(`C:\Tools\wherefrom.exe`)
	if !strings.Contains(winCmd, `conhost.exe --headless`) || !strings.Contains(winCmd, `popup`) || !strings.Contains(winCmd, `C:\Tools\wherefrom.exe`) || !strings.Contains(winCmd, "%1") {
		t.Fatalf("unexpected windows context cmd: %s", winCmd)
	}

	winRun := FormatWindowsAutostartCommand(`C:\Tools\wherefrom.exe`)
	if winRun != `"C:\Tools\wherefrom.exe" watch --quiet` {
		t.Fatalf("unexpected windows autostart cmd: %s", winRun)
	}
}
