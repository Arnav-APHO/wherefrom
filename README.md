<p align="center">
  <img src="internal/assets/logo.png" width="76" alt="wherefrom logo" />
</p>

<h1 align="center">wherefrom</h1>

<p align="center">
  Find out where any downloaded file came from — and why it's on your computer.<br/>
  Single binary. Pure Go. Zero cloud. Zero telemetry.
</p>

```text
  BitChord-1.12.0-win-x64.exe  ·  120 MB
  ├─ From:       github.com  (Releases · TeamBitChord/BitChord-PC)
  ├─ App:        Chrome  (confidence: high · browser_db)
  ├─ Downloaded: 3 days ago  (2026-12-24 04:09)
  ├─ URL:        https://release-assets.githubusercontent.com/...
  └─ Note:       (none)
```

## Install

Requires [Go 1.23+](https://go.dev/dl/) (zero CGO):

```sh
git clone https://github.com/Arnav-APHO/wherefrom.git
cd wherefrom
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o wherefrom ./cmd/wherefrom
```

*(On Windows, use `-o wherefrom.exe`.)*

## Usage

```sh
wherefrom scan                     # Index Downloads & Desktop + browser histories
wherefrom report.pdf               # Inspect a file (add --json for scripts)
wherefrom search github            # Full-text search names, domains, titles, notes
wherefrom note report.pdf "Taxes"  # Attach a 1-line note (#tags supported)
wherefrom forgot --days 30         # Read-only report of old unlabeled files
wherefrom ui                       # Open local web dashboard (127.0.0.1)
wherefrom watch                    # Run quiet background watcher
wherefrom status                   # Show DB stats, browsers & integrations
wherefrom export --format csv      # Export everything (json or csv)
```

Optional: `wherefrom context-menu install` · `wherefrom autostart enable` · `extension/` (6.25 KB MV3 bridge).

## Footprint

| | |
| :--- | :--- |
| Binary | **9.8 MB** (win) · **~4 MB** compressed (linux / macOS) |
| Idle watcher | **9.62 MB** RAM · **0.0%** CPU |
| Scan speed | **209 ms** (120 files) · **3.8 s** (787 real Downloads) |
| Network | **0 bytes** outbound (`127.0.0.1` only for `ui` / extension) |

## Privacy

- **100% local.** No accounts, no cloud, no analytics, no outbound traffic.
- **Read-only browser snapshots.** Copies `History` / `places.sqlite` to temp, queries `?mode=ro`, deletes immediately.
- **Secret scrubbing on by default.** Strips `token`, `jwt`, `sig`, `X-Amz-*`, `X-Goog-*`, `utm_*`, `fbclid`, `gclid` (`--keep-query` to opt out).
- **Never auto-deletes files.** Local UI is strictly `127.0.0.1` with token auth and CSP.

Delete `%LOCALAPPDATA%\wherefrom`, `~/Library/Application Support/wherefrom`, or `~/.local/share/wherefrom` to wipe all stored data.

## License

[MIT](LICENSE)
