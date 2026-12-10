# Magneto

A self-hosted, put.io-style download manager built with **Laravel Go**, **Inertia v3**, **React 19**, and **Tailwind CSS v4** — with an optional **cross-platform Electron desktop app** (macOS, Windows, Linux) and built-in **MCP server** for AI agents.

Download torrents, magnet links, direct URLs, and video/audio pages (`yt-dlp`) onto an isolated local VM or cloud server, scan them for threats, extract archives automatically, and manage everything from a clean dark UI, REST API, or AI assistant.

![Magneto Transfers queue showing live torrent, yt-dlp media, ClamAV scanning, auto-extraction, and quarantine status](resources/images/magneto-transfers.png)

---

## Features

- **Embedded Download Engine (`downloader/`):**
  - `magnet:` links and `.torrent` files (with pre-download file selection & one-click sample/NFO skip) via `anacrolix/torrent` (DHT & PEX enabled, seeding disabled by default, staged cleanly out of sight until 100% complete).
  - Rate-limited direct HTTP/HTTPS downloads (including URLs that redirect to `.torrent` files or `magnet:` links) and drag-and-drop file uploads.
  - **`yt-dlp` media integration:** Auto-detects video/audio pages (YouTube, Vimeo, Twitch, TikTok, Instagram, SoundCloud, Bandcamp, Rumble, etc.) or force `yt-dlp` on any supported site with `Best MP4`, `1080p`, `720p`, and `Audio (MP3)` presets.
- **RSS Automation (`rss/`, `commands/poll_rss.go`):**
  - Subscribe to RSS 2.0 and Atom feeds (torrents, magnets, direct files, or YouTube channels) polled automatically every 10 minutes.
  - Case-insensitive Include/Exclude keyword rules (`,` for OR, `&` for AND), *"only transfer new items"*, optional oldest-file pruning when disk space runs low, pause/resume, and manual **Check now**.
- **Pure-Go Archive Extraction (`vault/`):**
  - Auto-extracts `.zip`, `.tar`, `.tar.gz`/`.tgz`, `.tar.bz2`, `.tar.xz`, `.tar.zst`, `.7z`, and `.rar` archives using `mholt/archives` with zip-slip, symlink-escape, and size/file-count guardrails.
- **Pluggable Threat Scanning (`scanner/`):**
  - Supports `noop` (default), **ClamAV** (`clamd` `INSTREAM` over Unix socket or TCP, reporting files above the configured stream limit as skipped), **VirusTotal** (SHA-256 hash lookup), and **`hybrid`** (ClamAV + VirusTotal).
  - A detection moves the transfer’s downloaded files and extracted output into private quarantine and revokes their existing share links. Folder downloads exclude quarantined files. A scanner failure stops automatic extraction.
  - In **Transfers**, **Re-scan** restores the files only after every quarantined item scans clean and its original path is free. **Delete + Files** permanently removes the quarantined copy. Old share links stay invalid in both cases, even if the filename is reused.
- **File Browser, 14-Day Trash & Sharing:**
  - Browse, search (`/` shortcut), sort, rename, move, preview (video, audio, images, PDF, text), download individual files with HTTP Range support, or stream folders and multi-file selections as on-the-fly `.zip` archives.
  - Optional **Trash** (`/trash`, enabled by default) retains deleted files for 14 days with one-click Restore and hourly auto-purge (`trash:purge`).
  - Temporary expiring signed download links (`1–168` hours).
  - Configurable sidebar disk usage display (`Simple` vs `Detailed` Files/Trash/Free breakdown; `free` vs `used`).
- **Notifications, Webhooks & Appearance:**
  - Native OS notifications when transfers finish, fail, or are quarantined.
  - Completion webhooks (`POST` JSON + optional HMAC-SHA256 `X-Magneto-Signature` header) with built-in Discord and Slack `content`/`text` compatibility and a **Send test** button.
  - 10 selectable Tailwind accent palettes (default `orange`) persisted per user.
- **Single-User Auth, REST API & MCP Server:**
  - First visit creates the owner account and locks registration automatically.
  - Personal `mg_...` bearer tokens for `/api/*`, browser bookmarklet, Raycast/Shortcuts, and the built-in 23-tool MCP server in `Magneto.app`.

---

## Local Development

### Prerequisites

- **Go 1.27+**
- **Node.js 22+** and `npm`
- *(Optional)* `yt-dlp` and `ffmpeg` on `PATH` for video/audio downloads

### Run Locally

```bash
cp .env.example .env
go run . migrate
npm install
npm run dev
```

`npm run dev` starts three processes together:
- Go web server (via `air` hot reload, default `http://localhost:42080`)
- Go queue worker (`queue:work` for downloads, scanning, extraction, and webhooks)
- Vite+ dev server

Open `http://localhost:42080` to create your owner account (registration closes automatically afterward).

To run scheduled tasks (RSS polling & hourly trash purge) locally:

```bash
go run . schedule:run
```

---

## Configuration

Configure Magneto via `.env` (see [`.env.example`](.env.example) and [`deploy/env.vm.example`](deploy/env.vm.example)):

| Variable | Default | Description |
| --- | --- | --- |
| `APP_URL` | `http://localhost:42080` | Public base URL (must match the host you access Magneto on in production) |
| `SERVER_PORT` | `42080` | HTTP server listen port (set to override the default port) |
| `DATABASE_URL` | `sqlite:storage/magneto.sqlite` | SQLite path or PostgreSQL DSN (`postgres://...`) |
| `MAGNETO_STORAGE_PATH` | `storage/magneto` | Directory where downloaded/extracted vault files are stored |
| `MAGNETO_TORRENT_PORT` | `42069` | BitTorrent listen port |
| `MAGNETO_ALLOW_SEEDING` | `false` | Keep seeding torrents after completion (`false` stops immediately) |
| `MAGNETO_DOWNLOAD_LIMIT_KBPS` | `0` | Global download rate limit in KB/s (`0` = unlimited) |
| `MAGNETO_MIN_FREE_MB` | `512` | Minimum free disk space guardrail before downloading/extracting |
| `MAGNETO_AUTO_EXTRACT_DEFAULT` | `true` | Default value of auto-extract for new transfers |
| `MAGNETO_YTDLP_BIN` | `yt-dlp` | Path or binary name for `yt-dlp` |
| `MAGNETO_SCANNER_DRIVER` | `noop` | Threat scanner: `noop`, `clamav`, `virustotal`, or `hybrid` |
| `MAGNETO_CLAMAV_ADDRESS` | `unix:///run/clamav/clamd.ctl` | ClamAV `clamd` Unix socket (`unix://...`) or TCP (`host:port`) |
| `MAGNETO_VIRUSTOTAL_API_KEY` | *(empty)* | VirusTotal API key (used by `virustotal` and `hybrid` drivers) |

---

## Deploying to a Cloud VM (Ubuntu / Debian)

Everything needed to deploy Magneto to a cloud VM (DigitalOcean Droplet, Hetzner, Linode, AWS EC2, etc.) lives in `deploy/`:

- `deploy/deploy-vm.sh` — Builds frontend assets, cross-compiles a static Linux binary (`CGO_ENABLED=0`), and deploys over SSH.
- `deploy/setup-vm.sh` — Idempotent server bootstrap: creates the unprivileged `magneto` user, `/opt/magneto`, `/var/lib/magneto/vault`, `.env`, generates `APP_KEY`, runs `migrate --force`, and installs hardened systemd units.
- `deploy/magneto-web.service` & `deploy/magneto-worker.service` — Hardened systemd units (`ProtectSystem=strict`, `ProtectHome=true`, `NoNewPrivileges=true`, writable only in `/var/lib/magneto`).
- `deploy/magneto-scheduler.service` & `deploy/magneto-scheduler.timer` — Runs `schedule:run` every minute for 10-minute RSS polling and hourly 14-day Trash expiration.

### 1. One-Command Deploy

```bash
# x86_64 cloud VM (e.g. DigitalOcean Droplet, standard VPS)
ARCH=amd64 ./deploy/deploy-vm.sh root@<server-ip>

# ARM64 cloud VM (e.g. Hetzner CAX, AWS Graviton, Ubuntu ARM64 VM)
ARCH=arm64 ./deploy/deploy-vm.sh ubuntu@<server-ip>

# Custom SSH port
SSH_PORT=2222 ./deploy/deploy-vm.sh ubuntu@127.0.0.1
```

### 2. HTTPS Reverse Proxy (Recommended for Cloud VMs)

Magneto listens on `0.0.0.0:42080` by default (configurable via `SERVER_PORT`) and trusts standard reverse-proxy headers (`X-Forwarded-Proto`, `X-Forwarded-Host`). Put **Caddy**, **Nginx**, or **Tailscale Serve** in front of it for automatic TLS, then update `APP_URL` in `/opt/magneto/.env`:

```caddyfile
magneto.example.com {
    reverse_proxy 127.0.0.1:42080
}
```

```bash
sudo sed -i 's|^APP_URL=.*|APP_URL=https://magneto.example.com|' /opt/magneto/.env
sudo systemctl restart magneto-web magneto-worker
```

When upgrading an existing installation, stop the web server and workers, back up the database and vault together, then run `./magneto migrate --force` as the service user before restarting. The migration moves files still present at previously quarantined paths into `.magneto-quarantine` under the configured vault. Keep this directory with the database when making backups. Revocation prevents future downloads through Magneto. Copies already downloaded cannot be recalled.

### 3. Optional: Install `yt-dlp`, `ffmpeg`, `deno`, and ClamAV

```bash
# Video/audio downloads (ffmpeg + latest upstream yt-dlp + deno JS runtime for YouTube)
sudo apt update && sudo apt install -y ffmpeg unzip
ARCH=$(uname -m) # x86_64 or aarch64
sudo curl -fsSL "https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux$([ "$ARCH" = "aarch64" ] && echo _aarch64)" -o /usr/local/bin/yt-dlp
sudo chmod 0755 /usr/local/bin/yt-dlp
curl -fsSL "https://github.com/denoland/deno/releases/latest/download/deno-${ARCH}-unknown-linux-gnu.zip" -o /tmp/deno.zip
sudo unzip -o /tmp/deno.zip deno -d /usr/local/bin && sudo chmod 0755 /usr/local/bin/deno && rm -f /tmp/deno.zip

# Malware scanning (ClamAV daemon — 4 GB RAM recommended)
sudo apt install -y clamav-daemon
sudo systemctl enable --now clamav-daemon
sudo sed -i 's/^MAGNETO_SCANNER_DRIVER=.*/MAGNETO_SCANNER_DRIVER=clamav/' /opt/magneto/.env
sudo systemctl restart magneto-web magneto-worker
```

Check `/settings` to confirm `yt-dlp` version and scanner status.

---

## Deploying to a Local Isolated VM (VMPal Agent OS on macOS)

If you prefer running Magneto locally inside an isolated Linux VM with zero access to your Mac's filesystem or LAN (reachable strictly over a forwarded localhost port), `deploy/start-agentos.sh` supervises `clamd`, `freshclam`, `magneto serve`, `magneto queue:work`, and the `schedule:run` loop without requiring `systemd`:

1. Create an **Agent OS (`ubuntu:26.04`)** VM in VMPal with `internet: true`, 4 GB RAM (if using ClamAV), and forward host port `42080` → guest port `42080`.
2. Install `ffmpeg`, `yt-dlp`, `clamav`, `clamav-daemon`, and `ca-certificates` inside the VM, then unpack the Linux ARM64 binary + `public/` + `deploy/` into `/opt/magneto`.
3. Copy `deploy/start-agentos.sh` to `/opt/magneto/start-agentos.sh`, configure `/opt/magneto/.env` (`APP_URL=http://localhost:42080`), and set the VM's VMPal `startCommand` to `/opt/magneto/start-agentos.sh`.

---

## Desktop App (`desktop/` — macOS, Windows, Linux)

Magneto includes a self-contained Electron desktop app (`desktop/`) for **macOS, Windows, and Linux** that connects to either a local VM or a remote cloud server:

- **Live Local Download Tray:** Downloading files or streaming `Folder ZIP` archives to your computer opens a collapsible bottom-right download tray showing transferred bytes, percentage, live speed (MB/s), ETA, **Pause / Resume / Cancel**, native Dock/taskbar progress bar, **Show in Finder / Explorer**, and OS completion notifications.
- **Native Desktop UX:** Frameless dark `hiddenInset` titlebar on macOS, custom Magneto icons (`.icns`, `.ico`, `.png`), system tray / menu bar icon, live Dock transfer badge, and native OS notifications for finished transfers.
- **Native `magnet:` & `.torrent` Handling:** Clicking a `magnet:` link or opening a `.torrent` file launches Magneto straight into **+ New Transfer** with the link or inspected torrent file list preloaded.
- **Server Switcher & VMPal Auto-Start:** Defaults to `http://localhost:42080` (with optional background VMPal VM auto-start on macOS), or point it at any cloud/Tailscale URL anytime via **Change Server URL… (`⌘,` / `Ctrl+,`)**.

```bash
# Install desktop dependencies & run in development
npm --prefix desktop install
npm --prefix desktop start

# macOS: build Magneto.app (desktop/dist/mac-arm64/Magneto.app) or distributable .dmg
npm --prefix desktop run pack
npm --prefix desktop run dist:mac

# Windows: build NSIS installer (x64/arm64) + portable .exe
npm --prefix desktop run dist:win

# Linux: build AppImage + .deb (x64/arm64)
npm --prefix desktop run dist:linux
```

Desktop installers are built locally from source with the commands above. Pushing a version tag (e.g. `git tag v0.1.0 && git push origin v0.1.0`) or triggering **Actions → Release** builds and publishes the Linux server (`amd64`/`arm64`) bundles automatically via [`.github/workflows/release.yml`](.github/workflows/release.yml).

---

## AI Agents & Built-in MCP Server

`Magneto` desktop embeds a **23-tool Model Context Protocol (MCP) server** (powered by `@modelcontextprotocol/sdk`) over **both** transports:

1. **Streamable HTTP** (`http://127.0.0.1:42070/mcp`) — loopback-only (`127.0.0.1`), toggleable from the tray or **AI Agents (MCP Server)…** while the desktop app is running.
2. **Stdio** (`<Magneto executable> --mcp`) — runs headlessly on demand from any MCP client (even while the GUI app is open) and automatically wakes your local VMPal VM on macOS if configured.

### Quick Setup

1. Inside `Magneto.app`, open **Settings → API Token → Generate API token**.
2. Click **Use for Desktop MCP** (stores the token with `0600` permissions and starts the HTTP MCP server).
3. Open **Magneto → AI Agents (MCP Server)…** to copy either JSON config snippet for your AI client:

```json
{
  "mcpServers": {
    "magneto": {
      "url": "http://127.0.0.1:42070/mcp"
    }
  }
}
```

### Exposed MCP Tools (23)

- **Status:** `magneto_status`
- **Transfers:** `magneto_list_transfers`, `magneto_add_transfer`, `magneto_delete_transfer`, `magneto_retry_transfer`, `magneto_rescan_transfer`, `magneto_clear_finished_transfers`
- **Files & Vault:** `magneto_list_files`, `magneto_search_files`, `magneto_create_folder`, `magneto_rename_file`, `magneto_move_files`, `magneto_extract_archive`, `magneto_share_file`, `magneto_delete_files`
- **RSS Automation:** `magneto_list_rss`, `magneto_add_rss`, `magneto_check_rss`, `magneto_toggle_rss`, `magneto_delete_rss`
- **Trash:** `magneto_list_trash`, `magneto_restore_trash`, `magneto_empty_trash`

---

## REST API & Webhooks

Generate a personal bearer token (`mg_...`) under **Settings → API Token** to interact with `/api/*` directly from scripts, Raycast, or Apple Shortcuts:

```bash
curl -X POST https://magneto.example.com/api/transfers \
  -H "Authorization: Bearer mg_your_token_here" \
  -H "Content-Type: application/json" \
  -d '{"source":"magnet:?xt=urn:btih:...","target_dir":"Downloads","auto_extract":true}'
```

### Completion Webhooks

Configure a webhook URL under **Settings → Notifications & Webhooks**. Magneto posts JSON with `X-Magneto-Event` (`transfer.completed`, `transfer.failed`, `transfer.quarantined`, or `transfer.test`) and, when a signing secret is configured, `X-Magneto-Signature: sha256=<hmac-sha256-hex>` over the raw request body. Payloads include `content` and `text` summary fields so Discord and Slack incoming webhooks work directly.

---

## Testing & Verification

```bash
go test -race ./...
go vet ./...
npm run types:check
npm run check
npm run build
```
