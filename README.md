# Magneto

A self-hosted put.io-style download manager built with **Laravel for Go**, **Inertia v3**, **React**, and **Tailwind CSS**.

## Features

- **Embedded Download Engine (`downloader/`):** Downloads `magnet:` links, `.torrent` files (via `github.com/anacrolix/torrent` with DHT & PEX, seeding disabled by default), direct HTTP/HTTPS file URLs, direct uploads, and video/audio pages via **`yt-dlp`** (YouTube, Vimeo, Twitch, TikTok, SoundCloud, etc. — auto-detected or toggled manually with `Best MP4`, `1080p`, `720p`, and `Audio MP3` presets).
- **RSS Automation (`rss/` & `commands/poll_rss.go`):** Subscribe to RSS 2.0 or Atom feeds (torrents, magnets, files, or YouTube channels) with put.io-style case-insensitive Include/Exclude filters (`,` for OR, `&` for AND), *"only transfer new items"*, optional oldest-file pruning on low disk space, manual *"Check now"*, and automatic 10-minute polling (`rss:poll` via `schedule:run`).
- **Pure-Go Archive Extraction (`vault/`):** Automatically extracts `.zip`, `.tar`, `.tar.gz`/`.tgz`, `.tar.bz2`, `.tar.xz`, `.tar.zst`, `.7z`, and `.rar` archives into directories (with per-transfer toggle and manual extract in the file browser) using `github.com/mholt/archives`, protected against zip-slip path traversal.
- **Pluggable Threat Scanner (`scanner/`):** Ships with `noop` (default) and a built-in **ClamAV** (`clamd` `INSTREAM` socket/TCP) driver (`MAGNETO_SCANNER_DRIVER=clamav`). Infected transfers are automatically quarantined and skipped by auto-extract.
- **File Browser & On-the-Fly Streaming ZIPs:** Browse downloaded/extracted directories, download individual files (with HTTP Range/resume support), or stream any folder or multi-file selection as a `.zip` without creating temp archives on disk.
- **Single-User Auth:** First visit creates the owner account and automatically locks registration thereafter.

## Local Development

```bash
go run . migrate
npm run dev
```

`npm run dev` runs three processes together:
- Go web server (via `air` hot reload)
- Go queue worker (`queue:work`, processes downloads, scans, and archive extraction)
- Vite+ dev server

## Deploying to VMPal (Ubuntu ARM64 VM) or DigitalOcean Droplet

Everything needed for an isolated Linux VM deployment lives in `deploy/`:
- `deploy/deploy-vm.sh` — Cross-compiles the static Linux binary + frontend bundle on your Mac and deploys over SSH.
- `deploy/setup-vm.sh` — Idempotent VM bootstrap (creates the `magneto` user, `/opt/magneto`, `/var/lib/magneto/vault`, `.env`, generates `APP_KEY`, runs migrations, and installs/restarts hardened systemd services).
- `deploy/magneto-web.service`, `deploy/magneto-worker.service`, & `deploy/magneto-scheduler.{service,timer}` — Hardened systemd units (`ProtectSystem=strict`, `ProtectHome=true`, `NoNewPrivileges=true`, writable only in `/var/lib/magneto`) plus a 1-minute scheduler timer for RSS polling.

### One-command deploy

```bash
# VMPal Ubuntu ARM64 VM (default ARCH=arm64)
./deploy/deploy-vm.sh ubuntu@<vm-ip>

# Custom SSH port (e.g. VMPal port forwarding)
SSH_PORT=2222 ./deploy/deploy-vm.sh ubuntu@127.0.0.1

# DigitalOcean Droplet (x86_64)
ARCH=amd64 ./deploy/deploy-vm.sh root@<droplet-ip>
```

### Installing `yt-dlp` & `ffmpeg` inside the VM (optional, for video/audio downloads)

```bash
sudo apt update && sudo apt install -y ffmpeg yt-dlp
```

Magneto automatically detects `yt-dlp` on `PATH` (or set `MAGNETO_YTDLP_BIN=/path/to/yt-dlp` in `.env`) and shows its availability and version on `/settings`.

### Enabling ClamAV inside the VM (optional, recommended with 4 GB RAM)

```bash
sudo apt update && sudo apt install -y clamav-daemon
sudo systemctl enable --now clamav-daemon
sudo sed -i 's/^MAGNETO_SCANNER_DRIVER=.*/MAGNETO_SCANNER_DRIVER=clamav/' /opt/magneto/.env
sudo systemctl restart magneto-web magneto-worker
```

## Verification Commands

```bash
go test -race ./...
go vet ./...
npm run types:check
npm run check
npm run build
```

## macOS Desktop App (`desktop/`)

Magneto includes a self-contained Electron wrapper for macOS with a frameless dark titlebar, menu bar tray icon, Dock transfer badge & completion notifications, native `magnet:` and `.torrent` handling, switchable server URL, and automatic VMPal VM startup:

```bash
# Run in development
npm --prefix desktop install
npm --prefix desktop start

# Build signed Magneto.app (desktop/dist/mac-arm64/Magneto.app)
npm --prefix desktop run pack

# Build distributable .dmg
npm --prefix desktop run dist
```

### Built-in MCP Server for AI Agents

`Magneto.app` exposes a 20-tool MCP server (transfers, vault file management, and RSS automation) over **both**:
- **Streamable HTTP** (`http://127.0.0.1:42070/mcp`, loopback-only, toggleable from **Magneto → AI Agents (MCP Server)…** or the menu bar tray)
- **Stdio** (`Magneto.app/Contents/MacOS/Magneto --mcp`, spawns on demand and auto-wakes your VMPal VM if asleep)

Generate a personal API token under **Settings → API Token** and click **Use for Desktop MCP** to connect it in one click, then copy either MCP JSON config snippet from **AI Agents (MCP Server)…**.
