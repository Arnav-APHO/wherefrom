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

## Why

Downloads fill up with `invoice (3).pdf` and `setup.exe` that lose all context the moment you move, rename, or clear browser history. `wherefrom` recovers origins immediately from files **already on your disk** using OS metadata and read-only browser history snapshots — then remembers future downloads quietly.

## Download

Grab the binary for your OS from [**Releases**](https://github.com/Arnav-APHO/wherefrom/releases/latest):

| OS | File |
| :--- | :--- |
| Windows (64-bit) | `wherefrom-windows-amd64.exe` |
| macOS (Apple Silicon) | `wherefrom-darwin-arm64.tar.gz` |
| macOS (Intel) | `wherefrom-darwin-amd64.tar.gz` |
| Linux (64-bit) | `wherefrom-linux-amd64.tar.gz` |
| Linux (ARM64) | `wherefrom-linux-arm64.tar.gz` |

SHA-256 checksums are in `checksums.txt`.

Or build from source ([Go 1.23+](https://go.dev/dl/), zero CGO):

```sh
git clone https://github.com/Arnav-APHO/wherefrom.git
cd wherefrom
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o wherefrom ./cmd/wherefrom
```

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

### Optional OS integration

```sh
wherefrom context-menu install     # Right-click "Where is this from?" (with popup on Windows)
wherefrom autostart enable         # Start quiet watcher on login
wherefrom token                    # Token for optional browser extension (extension/)
```

## Footprint

Measured on Windows (`amd64`, Go `1.27.5`, `CGO_ENABLED=0`, stripped):

| | |
| :--- | :--- |
| Binary size | **10.89 MB** (win) · **10.44 MB** (linux) · **10.20 MB** (mac arm64) · **10.83 MB** (mac amd64) |
| Idle watcher RAM / CPU | **9.62 MB** RSS · **0.0%** idle CPU |
| Scan speed | **209 ms** (120 files) · **3.8 s** (787 real Downloads) |
| SQLite size | **896 KB** (1,120 files) |
| Network traffic | **0 bytes** outbound (`127.0.0.1` only for `ui` / extension bridge) |
| Browser extension | **6.25 KB** (`extension/`, optional MV3) |

*(Linux/macOS binaries are cross-compiled and verified via CI; runtime benchmarks above are from Windows.)*

## Privacy

- **100% local.** No accounts, no cloud, no analytics, no outbound requests.
- **Read-only browser snapshots.** Copies `History` / `places.sqlite` to a temp dir, reads with `?mode=ro`, deletes immediately.
- **Secret scrubbing on by default.** Strips `token`, `jwt`, `sig`, `X-Amz-*`, `X-Goog-*`, `utm_*`, `fbclid`, `gclid`, and embedded credentials (override with `--keep-query`).
- **Hardened local UI.** Strictly `127.0.0.1`, per-install token (`X-Wherefrom-Token`), `Host`/`Origin` checks, strict CSP. Never auto-deletes files.

Data lives in one folder (`%LOCALAPPDATA%\wherefrom`, `~/Library/Application Support/wherefrom`, or `~/.local/share/wherefrom`; override with `WHEREFROM_DATA_DIR`). Delete it to wipe everything.

## License

[MIT](LICENSE)
