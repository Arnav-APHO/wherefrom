package metadata

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"howett.net/plist"
)

func TestParseZoneIdentifierFixtures(t *testing.T) {
	normal, err := os.ReadFile(filepath.Join("..", "..", "testdata", "zone_normal.ini"))
	if err != nil {
		t.Fatal(err)
	}
	res, ok := ParseZoneIdentifier(normal)
	if !ok {
		t.Fatal("expected zone_normal.ini to parse")
	}
	if res.ZoneID == nil || *res.ZoneID != 3 {
		t.Fatalf("expected ZoneID=3, got %v", res.ZoneID)
	}
	ev := res.ToEvent(1, time.Now(), false)
	if ev.SourceDomain != "github.com" {
		t.Fatalf("got domain %q, want github.com", ev.SourceDomain)
	}
	if ev.HostURL != "https://github.com/org/repo/releases/download/v2.4/report.pdf" {
		t.Fatalf("expected scrubbed HostURL, got %q", ev.HostURL)
	}

	minimal, err := os.ReadFile(filepath.Join("..", "..", "testdata", "zone_minimal.ini"))
	if err != nil {
		t.Fatal(err)
	}
	resMin, ok := ParseZoneIdentifier(minimal)
	if !ok || resMin.ZoneID == nil || *resMin.ZoneID != 3 || resMin.HostURL != "" {
		t.Fatalf("unexpected minimal parse: ok=%v res=%+v", ok, resMin)
	}

	malformed, err := os.ReadFile(filepath.Join("..", "..", "testdata", "zone_malformed.ini"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ParseZoneIdentifier(malformed); ok {
		t.Fatal("expected malformed fixture to return ok=false")
	}
}

func TestParseWhereFromsPlist(t *testing.T) {
	xmlData, err := os.ReadFile(filepath.Join("..", "..", "testdata", "wherefroms.xml.plist"))
	if err != nil {
		t.Fatal(err)
	}
	res, ok := ParseWhereFromsPlist(xmlData)
	if !ok {
		t.Fatal("expected XML plist to parse")
	}
	ev := res.ToEvent(1, time.Now(), false)
	if ev.SourceDomain != "example.com" || ev.HostURL != "https://example.com/files/report.pdf" {
		t.Fatalf("unexpected plist event: %+v", ev)
	}

	// Binary plist round-trip.
	binData, err := plist.Marshal([]string{
		"https://go.dev/dl/go1.23.darwin-arm64.pkg?token=secret",
		"https://go.dev/dl/",
	}, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	resBin, ok := ParseWhereFromsPlist(binData)
	if !ok {
		t.Fatal("expected binary plist to parse")
	}
	evBin := resBin.ToEvent(2, time.Now(), false)
	if evBin.SourceDomain != "go.dev" || evBin.HostURL != "https://go.dev/dl/go1.23.darwin-arm64.pkg" {
		t.Fatalf("unexpected binary plist event: %+v", evBin)
	}
}

func TestParseXDGOrigin(t *testing.T) {
	res, ok := ParseXDGOrigin([]byte("https://example.org/file.tar.gz\x00"), []byte("https://example.org/releases"))
	if !ok {
		t.Fatal("expected XDG origin to parse")
	}
	ev := res.ToEvent(1, time.Now(), false)
	if ev.SourceLayer != "xattr_xdg" || ev.SourceDomain != "example.org" {
		t.Fatalf("unexpected XDG event: %+v", ev)
	}
	if _, ok := ParseXDGOrigin(nil, nil); ok {
		t.Fatal("expected empty XDG values to return false")
	}
}

func TestReadNonExistentFileGraceful(t *testing.T) {
	res, err := Read(filepath.Join(t.TempDir(), "does-not-exist.pdf"))
	if err != nil || res != nil {
		t.Fatalf("expected graceful (nil, nil), got (%+v, %v)", res, err)
	}
}
