package sanitize

import (
	"testing"

	"github.com/wherefrom/wherefrom/internal/model"
)

func TestScrubURL(t *testing.T) {
	raw := "https://user:pass@example.com/dl/file.pdf?page=2&token=abc&X-Amz-Signature=xyz&utm_source=nl&fbclid=123&gclid=456&si=789#access_token=secret"
	got := ScrubURL(raw, false)
	want := "https://example.com/dl/file.pdf?page=2"
	if got != want {
		t.Fatalf("ScrubURL() = %q, want %q", got, want)
	}

	kept := ScrubURL(raw, true)
	if kept != "https://example.com/dl/file.pdf?page=2&token=abc&X-Amz-Signature=xyz&utm_source=nl&fbclid=123&gclid=456&si=789#access_token=secret" {
		t.Fatalf("ScrubURL(keepQuery=true) should strip userinfo but keep query, got %q", kept)
	}

	if ScrubURL("about:internet", false) != "" {
		t.Fatal("expected about:internet to scrub to empty string")
	}

	// GitHub release-assets style signed JWT + Azure/blob response params.
	gh := "https://release-assets.githubusercontent.com/1499062717/asset?jwt=eyJ0eXAiOiJKV1Qi&rscd=attachment&rsct=application%2Foctet-stream&spr=https"
	if gotGH := ScrubURL(gh, false); gotGH != "https://release-assets.githubusercontent.com/1499062717/asset" {
		t.Fatalf("expected JWT & rscd/rsct/spr scrubbed, got %q", gotGH)
	}
}

func TestExtractDomain(t *testing.T) {
	if got := ExtractDomain("https://www.github.com/org/repo/file.zip", ""); got != "github.com" {
		t.Fatalf("got %q, want github.com", got)
	}
	// CDN host should fall back to meaningful referrer domain.
	if got := ExtractDomain("https://objects.githubusercontent.com/blob/123", "https://github.com/org/repo/releases"); got != "github.com" {
		t.Fatalf("CDN fallback got %q, want github.com", got)
	}
	// Empty host uses referrer.
	if got := ExtractDomain("blob:https://example.com/uuid", "https://mail.google.com/mail/u/0/"); got != "mail.google.com" {
		t.Fatalf("blob fallback got %q, want mail.google.com", got)
	}
}

func TestEvaluateRisk(t *testing.T) {
	z3 := 3
	evUnknown := &model.ProvenanceEvent{SourceDomain: "shady-dl.example", ZoneID: &z3}
	badge := EvaluateRisk("setup.exe", evUnknown)
	if badge.Level != "caution" {
		t.Fatalf("expected caution for unknown ZoneId=3 exe, got %+v", badge)
	}

	evTrusted := &model.ProvenanceEvent{SourceDomain: "github.com", ZoneID: &z3}
	if EvaluateRisk("tool.exe", evTrusted).Level != "info" {
		t.Fatal("expected info for trusted github.com exe")
	}

	if EvaluateRisk("notes.pdf", evUnknown).Level != "none" {
		t.Fatal("expected none for non-executable pdf")
	}
}
