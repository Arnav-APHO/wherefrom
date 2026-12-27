package sanitize

import (
	"net/url"
	"strings"

	"github.com/wherefrom/wherefrom/internal/model"
)

// sensitiveParams are stripped by default to avoid storing secrets or tracking tokens.
var sensitiveParams = map[string]bool{
	"token":                          true,
	"access_token":                   true,
	"id_token":                       true,
	"refresh_token":                  true,
	"jwt":                            true,
	"code":                           true,
	"code_verifier":                  true,
	"nonce":                          true,
	"auth":                           true,
	"authuser":                       true,
	"authorization":                  true,
	"secret":                         true,
	"client_secret":                  true,
	"password":                       true,
	"passwd":                         true,
	"session":                        true,
	"sessionid":                      true,
	"phpsessid":                      true,
	"jsessionid":                     true,
	"sig":                            true,
	"signature":                      true,
	"key":                            true,
	"apikey":                         true,
	"api_key":                        true,
	"x-amz-signature":                true,
	"x-amz-credential":               true,
	"x-amz-security-token":           true,
	"x-amz-algorithm":                true,
	"x-amz-date":                     true,
	"x-amz-expires":                  true,
	"x-amz-signedheaders":            true,
	"x-goog-signature":               true,
	"x-goog-credential":              true,
	"x-goog-algorithm":               true,
	"googleaccessid":                 true,
	"policy":                         true,
	"expires":                        true,
	"expiration":                     true,
	"se":                             true,
	"sp":                             true,
	"sr":                             true,
	"st":                             true,
	"sv":                             true,
	"spr":                            true,
	"rscd":                           true,
	"rsct":                           true,
	"rsce":                           true,
	"rscl":                           true,
	"rscc":                           true,
	"skoid":                          true,
	"sktid":                          true,
	"skt":                            true,
	"ske":                            true,
	"sks":                            true,
	"skv":                            true,
	"fbclid":                         true,
	"gclid":                          true,
	"dclid":                          true,
	"msclkid":                        true,
	"mc_cid":                         true,
	"mc_eid":                         true,
	"si":                             true,
	"ref":                            true,
	"ref_src":                        true,
	"s":                              false,
	"response-content-disposition":   true,
	"response-content-type":          true,
	"response-cache-control":         true,
}

var sensitivePrefixes = []string{
	"utm_",
	"x-amz-",
	"x-goog-",
	"x-ms-",
}

// ScrubURL removes secret, signed-URL, and tracking query parameters (and fragments
// containing tokens) unless keepQuery is true. Invalid or empty strings are cleaned safely.
func ScrubURL(raw string, keepQuery bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	// Strip non-printable or wrapping quotes commonly found in ADS files.
	raw = strings.Trim(raw, "\"'\x00")
	if raw == "" || raw == "about:internet" || raw == "about:blank" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	// Never keep credentials embedded in URLs (user:pass@host).
	if u.User != nil {
		u.User = nil
	}
	if keepQuery {
		return u.String()
	}
	if u.RawQuery != "" {
		q, err := url.ParseQuery(u.RawQuery)
		if err == nil {
			changed := false
			for k := range q {
				lk := strings.ToLower(k)
				if isSensitiveParam(lk) {
					delete(q, k)
					changed = true
				}
			}
			if changed {
				u.RawQuery = q.Encode()
			}
		} else {
			// Malformed query string: drop it rather than risking secret leakage.
			u.RawQuery = ""
		}
	}
	// Drop fragments that look like OAuth/token hashes.
	if lf := strings.ToLower(u.Fragment); strings.Contains(lf, "token=") || strings.Contains(lf, "access_token=") || strings.Contains(lf, "sig=") {
		u.Fragment = ""
	}
	return u.String()
}

func isSensitiveParam(lowerKey string) bool {
	if sensitiveParams[lowerKey] {
		return true
	}
	for _, p := range sensitivePrefixes {
		if strings.HasPrefix(lowerKey, p) {
			return true
		}
	}
	return false
}

// ExtractDomain returns the normalized lowercase hostname (without leading "www.")
// from a URL, preferring referrer when host is a CDN/blob URL or empty.
func ExtractDomain(hostURL, referrerURL string) string {
	hd := hostOf(hostURL)
	rd := hostOf(referrerURL)

	// If host is empty or a blob: URL and a referrer exists, prefer the referrer domain.
	if hd == "" || (rd != "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(hostURL)), "blob:")) {
		if rd != "" {
			return rd
		}
		return hd
	}
	// For opaque CDN hosts, prefer a meaningful referrer domain if available.
	if rd != "" && isGenericCDN(hd) && !isGenericCDN(rd) {
		return rd
	}
	return hd
}

func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	// Handle blob:https://example.com/...
	raw = strings.TrimPrefix(raw, "blob:")
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" && scheme != "ftp" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	h = strings.TrimPrefix(h, "www.")
	return h
}

func isGenericCDN(domain string) bool {
	suffixes := []string{
		"googleusercontent.com",
		"githubusercontent.com",
		"githubassets.com",
		"amazonaws.com",
		"cloudfront.net",
		"storage.googleapis.com",
		"blob.core.windows.net",
		"discordapp.net",
		"fbsbx.com",
		"fastly.net",
		"akamaized.net",
		"r2.cloudflarestorage.com",
	}
	for _, s := range suffixes {
		if domain == s || strings.HasSuffix(domain, "."+s) {
			return true
		}
	}
	return false
}

// KnownServiceLabel maps common domains to a friendly display label.
func KnownServiceLabel(domain string) string {
	switch {
	case domain == "mail.google.com":
		return "Gmail"
	case domain == "drive.google.com":
		return "Google Drive"
	case domain == "docs.google.com":
		return "Google Docs"
	case domain == "github.com" || strings.HasSuffix(domain, ".github.com"):
		return "GitHub"
	case domain == "app.slack.com" || domain == "files.slack.com":
		return "Slack"
	case domain == "discord.com" || strings.HasSuffix(domain, "discordapp.com"):
		return "Discord"
	case domain == "notion.so" || strings.HasSuffix(domain, ".notion.so"):
		return "Notion"
	case domain == "web.whatsapp.com":
		return "WhatsApp Web"
	case domain == "figma.com":
		return "Figma"
	case domain == "dropbox.com":
		return "Dropbox"
	case domain == "outlook.live.com" || domain == "outlook.office.com":
		return "Outlook"
	default:
		return ""
	}
}

// EvaluateRisk computes a deterministic, local-only safety badge for a file.
// It never makes network calls or guesses malware.
func EvaluateRisk(filename string, ev *model.ProvenanceEvent) model.RiskBadge {
	cat := model.FileCategory(filename)
	isExec := cat == "installer"
	if !isExec {
		return model.RiskBadge{Level: "none"}
	}
	if ev == nil {
		return model.RiskBadge{
			Level:  "info",
			Reason: "Executable/script with no recorded download origin",
		}
	}
	if ev.ZoneID != nil && *ev.ZoneID >= 3 {
		if ev.SourceDomain == "" {
			return model.RiskBadge{
				Level:  "caution",
				Reason: "Internet/Restricted zone executable from unknown domain",
			}
		}
		if *ev.ZoneID == 4 {
			return model.RiskBadge{
				Level:  "caution",
				Reason: "Executable from Restricted zone (ZoneId=4)",
			}
		}
		if isTrustedDomain(ev.SourceDomain) {
			return model.RiskBadge{
				Level:  "info",
				Reason: "Downloaded executable from Internet zone (" + ev.SourceDomain + ")",
			}
		}
		return model.RiskBadge{
			Level:  "caution",
			Reason: "Executable downloaded from Internet zone (ZoneId=3 · " + ev.SourceDomain + ")",
		}
	}
	return model.RiskBadge{Level: "info", Reason: "Executable/installer file"}
}

func isTrustedDomain(d string) bool {
	trusted := []string{
		"github.com",
		"microsoft.com",
		"google.com",
		"mozilla.org",
		"apple.com",
		"python.org",
		"go.dev",
		"nodejs.org",
		"code.visualstudio.com",
	}
	for _, t := range trusted {
		if d == t || strings.HasSuffix(d, "."+t) {
			return true
		}
	}
	return false
}
