# Browser Extension (Optional, 6.25 KB)

Captures the exact tab title and referrer URL when a download completes — handy on Linux (where browsers no longer write `user.xdg.origin.url` xattrs) and for `blob:` downloads.

- Talks strictly to `http://127.0.0.1:<port>/api/extension/event` with your local token.
- Skips incognito downloads automatically.
- Silently no-ops if `wherefrom` isn't listening.

## Setup (Chrome / Edge / Brave / Vivaldi)

1. Run `wherefrom watch --listen 47821` (or `wherefrom ui`).
2. Run `wherefrom token` and copy the output.
3. Open `chrome://extensions` → enable **Developer mode** → **Load unpacked** → pick this folder.
4. Open the extension's **Options**, paste the token, and click **Save**.
