package metadata

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
	"time"

	"howett.net/plist"

	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/sanitize"
)

// Result holds normalized metadata extracted from OS-level attributes/ADS.
type Result struct {
	SourceLayer string
	HostURL     string
	ReferrerURL string
	SourceApp   string
	ZoneID      *int
	Confidence  int
}

// ToEvent converts a metadata Result into a ProvenanceEvent ready for storage.
func (r *Result) ToEvent(fileID int64, recordedAt time.Time, keepQuery bool) model.ProvenanceEvent {
	host := sanitize.ScrubURL(r.HostURL, keepQuery)
	ref := sanitize.ScrubURL(r.ReferrerURL, keepQuery)
	domain := sanitize.ExtractDomain(host, ref)
	conf := r.Confidence
	if conf == 0 {
		conf = 85
	}
	return model.ProvenanceEvent{
		FileID:       fileID,
		SourceLayer:  r.SourceLayer,
		HostURL:      host,
		ReferrerURL:  ref,
		SourceDomain: domain,
		SourceApp:    r.SourceApp,
		ZoneID:       r.ZoneID,
		RecordedAt:   recordedAt.UTC(),
		Confidence:   conf,
	}
}

// ParseZoneIdentifier parses the contents of a Windows NTFS Zone.Identifier ADS.
func ParseZoneIdentifier(data []byte) (*Result, bool) {
	// Strip UTF-8 BOM if present.
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	res := &Result{
		SourceLayer: "zone_id",
		Confidence:  90,
	}
	inSection := false
	foundAny := false

	scanner := bufio.NewScanner(bytes.NewReader(data))
	// Allow long URLs (default scanner limit is 64 KB).
	scanner.Buffer(make([]byte, 4096), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			inSection = sec == "zonetransfer"
			continue
		}
		if !inSection {
			// Tolerate malformed files missing the [ZoneTransfer] header if key=val matches.
			if !strings.Contains(line, "=") {
				continue
			}
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:idx]))
		val := strings.TrimSpace(line[idx+1:])
		switch key {
		case "zoneid":
			if z, err := strconv.Atoi(val); err == nil && z >= 0 && z <= 4 {
				res.ZoneID = &z
				foundAny = true
			}
		case "hosturl":
			cleaned := cleanADSURL(val)
			if cleaned != "" {
				res.HostURL = cleaned
				foundAny = true
			}
		case "referrerurl":
			cleaned := cleanADSURL(val)
			if cleaned != "" {
				res.ReferrerURL = cleaned
				foundAny = true
			}
		}
	}

	if !foundAny {
		return nil, false
	}
	if res.HostURL == "" && res.ReferrerURL == "" {
		res.Confidence = 30 // ZoneId alone without URL is still useful for safety badge
	}
	return res, true
}

func cleanADSURL(s string) string {
	s = strings.Trim(strings.TrimSpace(s), "\"'\x00")
	ls := strings.ToLower(s)
	if s == "" || ls == "about:internet" || ls == "about:blank" {
		return ""
	}
	return s
}

// ParseWhereFromsPlist parses a macOS com.apple.metadata:kMDItemWhereFroms plist
// (binary or XML plist containing []string{hostURL, referrerURL}).
func ParseWhereFromsPlist(data []byte) (*Result, bool) {
	if len(data) == 0 {
		return nil, false
	}
	var urls []string
	if _, err := plist.Unmarshal(data, &urls); err != nil {
		return nil, false
	}
	if len(urls) == 0 {
		return nil, false
	}
	res := &Result{
		SourceLayer: "xattr_plist",
		Confidence:  92,
	}
	if len(urls) >= 1 {
		res.HostURL = strings.TrimSpace(urls[0])
	}
	if len(urls) >= 2 {
		res.ReferrerURL = strings.TrimSpace(urls[1])
	}
	if res.HostURL == "" && res.ReferrerURL == "" {
		return nil, false
	}
	return res, true
}

// ParseXDGOrigin parses Linux user.xdg.origin.url and user.xdg.referrer.url values.
func ParseXDGOrigin(originURL, referrerURL []byte) (*Result, bool) {
	host := strings.TrimSpace(string(bytes.Trim(originURL, "\x00")))
	ref := strings.TrimSpace(string(bytes.Trim(referrerURL, "\x00")))
	if host == "" && ref == "" {
		return nil, false
	}
	return &Result{
		SourceLayer: "xattr_xdg",
		HostURL:     host,
		ReferrerURL: ref,
		Confidence:  88,
	}, true
}
