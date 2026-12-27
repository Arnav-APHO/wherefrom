package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/wherefrom/wherefrom/internal/model"
	"github.com/wherefrom/wherefrom/internal/sanitize"
)

func formatBytes(n int64) string {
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

func relativeTime(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	d := time.Since(t)
	if d < 0 {
		return "just now"
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d hr ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "1 day ago"
		}
		return fmt.Sprintf("%d days ago", days)
	default:
		months := int(d.Hours() / (24 * 30))
		if months < 12 {
			return fmt.Sprintf("%d mo ago", months)
		}
		return fmt.Sprintf("%d yr ago", months/12)
	}
}

func useColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func colorize(code, s string) string {
	if !useColor() {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func confidenceLabel(c int) string {
	switch {
	case c >= 80:
		return "high"
	case c >= 50:
		return "medium"
	default:
		return "low"
	}
}

func printFileCard(v *model.FileView) {
	if v == nil {
		return
	}
	header := fmt.Sprintf("  %s  ·  %s", colorize("1", v.File.Filename), colorize("2", formatBytes(v.File.FileSize)))
	fmt.Println(header)

	ev := v.BestEvent
	if ev != nil && (ev.SourceDomain != "" || ev.HostURL != "") {
		from := ev.SourceDomain
		if from == "" {
			from = "unknown domain"
		}
		label := sanitize.KnownServiceLabel(ev.SourceDomain)
		extra := ""
		if ev.PageTitle != "" {
			extra = "  (" + ev.PageTitle + ")"
		} else if label != "" {
			extra = "  (" + label + ")"
		}
		fmt.Printf("  ├─ %-11s %s%s\n", "From:", colorize("36", from), colorize("2", extra))

		app := ev.SourceApp
		if app == "" {
			app = "OS metadata"
		}
		layers := v.LayersSummary
		if layers == "" {
			layers = ev.SourceLayer
		}
		fmt.Printf("  ├─ %-11s %s  (confidence: %s · %s)\n", "App:", app, confidenceLabel(ev.Confidence), layers)
		ts := ev.RecordedAt.Local()
		fmt.Printf("  ├─ %-11s %s  (%s)\n", "Downloaded:", relativeTime(ts), ts.Format("2006-01-02 15:04"))
		if ev.HostURL != "" {
			fmt.Printf("  ├─ %-11s %s\n", "URL:", ev.HostURL)
		} else if ev.ReferrerURL != "" {
			fmt.Printf("  ├─ %-11s %s\n", "Referrer:", ev.ReferrerURL)
		}
	} else {
		fmt.Printf("  ├─ %-11s %s\n", "From:", colorize("33", "Unknown origin (no OS metadata — likely private mode or chat app)"))
		if ev != nil && ev.ZoneID != nil {
			fmt.Printf("  ├─ %-11s ZoneId=%d\n", "Zone:", *ev.ZoneID)
		}
	}

	if v.Risk.Level == "caution" {
		fmt.Printf("  ├─ %-11s %s\n", "Safety:", colorize("33", "⚠ "+v.Risk.Reason))
	}

	if v.Note != nil && v.Note.Text != "" {
		noteLine := v.Note.Text
		var extraTags []string
		lowerNote := strings.ToLower(v.Note.Text)
		for _, t := range v.Note.Tags {
			if !strings.Contains(lowerNote, "#"+strings.ToLower(t)) {
				extraTags = append(extraTags, "#"+t)
			}
		}
		if len(extraTags) > 0 {
			noteLine += "  " + colorize("2", strings.Join(extraTags, " "))
		}
		fmt.Printf("  └─ %-11s %s\n", "Note:", noteLine)
	} else {
		hint := fmt.Sprintf(`(none — run wherefrom note "%s" "...")`, v.File.Filename)
		fmt.Printf("  └─ %-11s %s\n", "Note:", colorize("2", hint))
	}
}

func printSearchResults(items []model.FileView) {
	if len(items) == 0 {
		fmt.Println("No matching files found.")
		return
	}
	for _, v := range items {
		domain := "unknown"
		if v.BestEvent != nil && v.BestEvent.SourceDomain != "" {
			domain = v.BestEvent.SourceDomain
		}
		line := fmt.Sprintf("  %-34s  %-22s  %8s  %s",
			truncate(v.File.Filename, 34),
			truncate(domain, 22),
			formatBytes(v.File.FileSize),
			relativeTime(v.File.FirstSeenAt),
		)
		fmt.Println(line)
		if v.Note != nil && v.Note.Text != "" {
			fmt.Printf("    %s\n", colorize("2", "note: "+v.Note.Text))
		}
	}
}

func printForgotGroups(groups []model.ForgotGroup, days int) {
	if len(groups) == 0 {
		fmt.Printf("No unannotated files older than %d days.\n", days)
		return
	}
	var totalBytes int64
	totalFiles := 0
	for _, g := range groups {
		totalBytes += g.TotalSize
		totalFiles += g.Count
	}
	fmt.Printf("  %s: %d files (%s) across %d origins older than %d days\n\n",
		colorize("1", "Forgotten Downloads"), totalFiles, formatBytes(totalBytes), len(groups), days)
	for _, g := range groups {
		fmt.Printf("  %s  ·  %d file(s)  ·  %s\n", colorize("36", g.Domain), g.Count, formatBytes(g.TotalSize))
		for _, f := range g.Files {
			fmt.Printf("    ├─ %-36s  %8s  %s\n", truncate(f.File.Filename, 36), formatBytes(f.File.FileSize), relativeTime(f.File.FirstSeenAt))
		}
	}
	fmt.Println("\n  Read-only report — wherefrom never auto-deletes files.")
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}
