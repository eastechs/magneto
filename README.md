# Magneto

A self-hosted, put.io-style download manager built with **Laravel Go**, **Inertia v3**, **React 19**, and **Tailwind CSS v4** — with an optional **cross-platform Electron desktop app** (macOS, Windows, Linux) and built-in **MCP server** for AI agents.

Download torrents, magnet links, direct URLs, and video/audio pages (`yt-dlp`) onto an isolated local VM or cloud server, scan them for threats, extract archives automatically, and manage everything from a clean dark UI, REST API, or AI assistant.

See the [changelog](CHANGELOG.md) for release notes and upgrade instructions.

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
  - Supports `noop` (default), **ClamAV** (`clamd` `INSTREAM` over Unix socket or TCP, checking large files in overlapping sections), **VirusTotal** (SHA-256 hash lookup), and **`hybrid`** (ClamAV + VirusTotal).
  - A detection moves the transfer’s downloaded files and extracted output into private quarantine and revokes their existing share links. Folder downloads exclude quarantined files. A scanner failure stops automatic extraction.
  - In **Transfers**, **Re-scan** restores the files only after every quarantined item scans clean and its original path is free. **Delete + Files** permanently removes the quarantined copy. Old share links stay invalid in both cases, even if the filename is reused.
- **File Browser, 14-Day Trash & Sharing:**
  - Browse, search (`/` shortcut), sort, rename, move, preview (video, audio, images, PDF, text), download individual files with HTTP Range support, or stream folders and multi-file selections as on-the-fly `.zip` archives.
  - Optional **Trash** (`/trash`, enabled by default) retains deleted files for 14 days with one-click Restore and hourly auto-purge (`trash:purge`).
  - Signed links expire in 1–168 hours and bind to the file version. Use **Files → Share → Revoke all links** to invalidate them early.
  - Configurable sidebar disk usage display (`Simple` vs `Detailed` Files/Trash/Free breakdown; `free` vs `used`).
- **Notifications, Webhooks & Appearance:**
  - Native OS notifications when transfers finish, fail, or are quarantined.
  - Completion webhooks (`POST` JSON + optional HMAC-SHA256 `X-Magneto-Signature` header) with built-in Discord and Slack `content`/`text` compatibility and a **Send test** button.
  - 10 selectable Tailwind accent palettes (default `orange`) persisted per user.
- **Single-User Auth, REST API & MCP Server:**
  - The first owner needs a short-lived server code. Registration closes after account creation.
  - Personal `mg_...` bearer tokens for `/api/*`, browser bookmarklet, Raycast/Shortcuts, and the built-in 23-tool MCP server in `Magneto.app`.

---

## Local Development

### Prerequisites

- **Go 1.27.5+**
- **Node.js 26 LTS** and `npm`
- *(Optional)* `yt-dlp` and `ffmpeg` on `PATH` for video/audio downloads

### Dependency checks

After `npm ci` and `npm --prefix desktop ci`, run `npm run audit:npm` to check both lockfiles for advisories and both sets of direct dependencies for newer releases. Include development dependencies because Electron ships inside Desktop. Check [Electron’s support schedule](https://releases.electronjs.org/schedule) when reviewing the runtime.

Run `go list -m -u -retracted all` and `govulncheck ./...` with the [Go vulnerability scanner](https://go.dev/doc/security/vuln/). The torrent library currently needs `mmsg` 1.1.1 because 1.2.0 changed the address API used by `go-libutp`.

### Run Locally

```bash
cp .env.example .env
go run . key:generate
go run . migrate
npm ci
go run . owner:code
npm run dev
```

`npm run dev` starts three processes together:
- Go web server (via `air` hot reload, default `http://localhost:42080`)
- Go queue worker (`queue:work` for downloads, scanning, extraction, and webhooks)
- Vite+ dev server

Open `http://localhost:42080` and enter the code to create your owner account. It lasts 10–20 minutes. Run `go run . owner:code` again if needed. Alternatively, run `go run . user:create --email you@example.com` and enter a password at the prompt. Keep your existing `APP_KEY` when upgrading.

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
| `MAGNETO_DOWNLOAD_LIMIT_KBPS` | `0` | Download budget in KiB/s per worker process. HTTP and BitTorrent share a limiter. Each active yt-dlp download reserves one concurrency slot’s share. Native tools and protocol overhead can cause bursts. Zero disables throttling. |
| `MAGNETO_WORKER_CONCURRENCY` | `3` | Parallel worker slots in the supplied launchers. Use an unquoted integer in the server .env and match the concurrency of manually started workers. |
| `MAGNETO_TRANSFER_TIMEOUT` | `168h` | Positive time limit per worker attempt, including scanning and extraction |
| `MAGNETO_TRANSFER_TRIES` | `3` | Total attempts for queued transfers, including attempts interrupted by reboot. Set at least two for automatic recovery. |
| `MAGNETO_DOWNLOAD_IDLE_TIMEOUT` | `10m` | Abort a download attempt with no progress, including metadata waits |
| `MAGNETO_CLAMAV_TIMEOUT` | `5m` | Deadline per ClamAV stream |
| `MAGNETO_TORRENT_METADATA_MB` | `32` | MiB of .torrent metadata for inspection, RSS, upload and HTTP recognition. Desktop reads its own environment. Payload size is independent. |
| `MAGNETO_FILE_TIMEOUT` | `1h` | Positive duration for creating transfers, re-scanning, sharing and extracting. Set proxy timeouts accordingly. Streaming the response is independent. |
| `MAGNETO_MAX_UPLOAD_MB` | `512` | MiB per multipart request including overhead. Allow for temporary storage and proxy limits when increasing this. URL and torrent downloads are independent. |
| `MAGNETO_MAX_EXTRACT_GB` | `50` | Maximum GiB of expanded output per archive |
| `MAGNETO_MAX_EXTRACT_FILES` | `100000` | Maximum entries per archive |
| `MAGNETO_MIN_FREE_MB` | `512` | Free space threshold before and during writes |
| `MAGNETO_AUTO_EXTRACT_DEFAULT` | `true` | Default value of auto-extract for new transfers |
| `MAGNETO_YTDLP_BIN` | `yt-dlp` | Path or binary name for `yt-dlp` |
| `MAGNETO_SCANNER_DRIVER` | `noop` | Threat scanner: `noop`, `clamav`, `virustotal`, or `hybrid` |
| `MAGNETO_ALLOW_UNSCANNED` | `false` | Permit extraction and sharing after a skipped scan |
| `MAGNETO_WEBHOOK_INCLUDE_NAMES` | `false` | Include transfer names in outgoing notifications |
| `MAGNETO_CLAMAV_ADDRESS` | `unix:///run/clamav/clamd.ctl` | ClamAV `clamd` Unix socket (`unix://...`) or TCP (`host:port`) |
| `MAGNETO_CLAMAV_MAX_STREAM_MB` | `25` | Maximum MiB per section streamed to ClamAV in `clamav` and `hybrid` modes. Accepts 1–2047. |
| `MAGNETO_VIRUSTOTAL_API_KEY` | *(empty)* | VirusTotal API key (used by `virustotal` and `hybrid` drivers) |

---

## Security and upgrades

- **Before upgrading**, stop the scheduler, worker and web service. Back up the database, vault (including hidden directories) and application key together. Run `./magneto migrate --force` as the service user from the application directory before restarting. The VM scripts run migrations. Reissue any required share links. Older path-based links stop working. Avoid logging signed query strings at the proxy.
- **Scanning** defaults to `noop`, so extraction and sharing stay blocked until you configure a scanner or explicitly accept skipped scans. Skips include unknown VirusTotal hashes and scans the daemon could not complete. A failure or detection always blocks issuance and extraction. Use the local ClamAV socket for privacy. VirusTotal receives hashes. The owner can still access raw unscanned downloads and should treat them as untrusted.
- **Storage** needs a dedicated vault volume or quota to protect the database. Concurrent and native writers can overshoot the free-space threshold. Monitor bytes and inodes. Optional RSS pruning removes only unchanged individual files recorded for that feed in its target folder after the upgrade. It skips directories and untracked files.
- **Network** requests to private destinations are restricted. Verify host firewall rules for all processes, especially native media tools, redirects and peer traffic. The Ubuntu worker unit denies private networks and permits the local DNS stub at `127.0.0.53`. Verify enforcement on your kernel and configure any necessary DNS or database exceptions narrowly. Apply equivalent restrictions on Agent OS and other hosts without systemd.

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

The commands above build the local checkout. To deploy a published Linux bundle, set `RELEASE_TAG` to an attested version tag, for example `RELEASE_TAG=vX.Y.Z ARCH=amd64 ./deploy/deploy-vm.sh ubuntu@host`. This requires an authenticated GitHub CLI and [verifies the attestation](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations) for the repository, workflow and tag before unpacking. Protect `v*` tags with a repository ruleset limiting creation, updates and deletion to release maintainers.

For initial setup, run `cd /opt/magneto && sudo -u magneto ./magneto owner:code` inside the VM. Use HTTPS or access the service through `ssh -L 42080:127.0.0.1:42080 ubuntu@host`.

### 2. HTTPS Reverse Proxy (Recommended for Cloud VMs)

The VM template binds to `127.0.0.1:42080`. Only loopback proxies are trusted. Existing installations should check `SERVER_HOST`, restrict direct backend access, and use a local HTTPS proxy. Set `APP_URL` in `/opt/magneto/.env` to the external HTTPS origin.

```caddyfile
magneto.example.com {
    reverse_proxy 127.0.0.1:42080
}
```

```bash
sudo sed -i 's|^APP_URL=.*|APP_URL=https://magneto.example.com|' /opt/magneto/.env
sudo systemctl restart magneto-web magneto-worker
```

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

### Restarting transfers

Use the database queue and shared database cache, and start the worker at boot. Restart the web and worker services after configuration changes. New jobs carry the configured timeout and attempt count. Interrupted reservations can take about a minute to return to the queue. The default retry delays are ten seconds and then one minute.

Magneto retains private staging files for failed and cancelled transfers. Retry reuses them. Removing the history entry also removes unfinished data. HTTP resumes only with a matching resource, a strong validator and an exact range response. Otherwise the worker downloads a fresh representation. A changing redirect URL can require a fresh download. Torrent clients recheck existing pieces and yt-dlp continues supported formats when its filenames match. A failed scan or extraction can be retried from the saved destination. Repeating an already successful network transfer requests a new copy.

ZIP downloads accept single byte ranges. Clients should send the original ETag in If-Range. The server regenerates the prefix for ZIP checksums, so a late range can take time to start. Browser multi-selection URLs use the signed-in account and expire after the configured transfer timeout.

### Scanning larger files

Magneto streams URL downloads to disk and checks the available space against the reported size and configured free-space reserve. It also checks the reserve during writes. Transfers offers direct file downloads with byte ranges for resuming. Directories still stream as ZIP archives. Signed file links support ranges until they expire or are revoked.

For completed transfers larger than the configured scan window or with extracted output, **Re-scan** runs on the queue worker. The API returns HTTP 202 and clients can poll `GET /api/transfers` until `scan_status` changes from `scanning`. Closing the browser leaves the scan running.

The ClamAV setting controls a single scan request. Larger files use sequential sections with a 64 KiB overlap. Magneto counts overlapping bytes once. If a section hits a daemon limit, Magneto halves the section size once for that file and retries at the same offset. Any remaining gaps are reported and block manual approval. When every section passes, Transfers shows **No threats detected** with **Scanned in sections** in the details. The API reports `segmented` for this result and `clean` for a successful whole-file scan. A segmented scan can miss threats that depend on whole-file structure. **Partial scan** indicates incomplete coverage. Re-scan earlier partial results to update their labels. Any detection still triggers quarantine during transfer processing.

Automatic extraction accepts complete section coverage and checks staged output before publication. Gaps block extraction. For a previously quarantined file, a section-only result keeps the file held until the owner chooses **Re-scan and release** and another scan passes. Detections, gaps and errors cannot release it. Cancel a running re-scan from Transfers or with DELETE /api/transfers/{id}?cancel_scan=1.

Files runs manual extraction and share checks in the worker. Section-only results still need owner confirmation. A single-use check is tied to the account, operation and exact file version for 30 minutes. Extracted content receives its own check. API clients cannot grant the section exception. The separate skipped-scan policy is unchanged.

For large API share and extraction requests, HTTP 202 returns an `operation` token. Repeat the same authenticated POST with that field and the original parameters after the Retry-After interval until the result is ready. Set `background: true` to queue smaller files too. Keep a shared cache available to the web and worker processes.

For a 512 MiB section size, set `MAGNETO_CLAMAV_MAX_STREAM_MB=512` in Magneto’s `.env`. Match the [ClamAV stream limit](https://docs.clamav.net/manual/Usage/ClamdProtocol.html) and [daemon scan limits](https://manpages.debian.org/unstable/clamav-daemon/clamd.conf.5.en.html) in `/etc/clamav/clamd.conf`. The following example allows 1 GiB of total scan work per section, including expanded archives, and two concurrent scans.

```text
StreamMaxLength 512M
MaxFileSize 512M
MaxScanSize 1024M
MaxThreads 2
AlertExceedsMax yes
```

Restart ClamAV, then restart Magneto’s web and worker processes. Use **Transfers → Re-scan** for files previously skipped. Compare the byte count in the scan summary with the file size. Keep `AlertExceedsMax` enabled so the daemon reports incomplete scans. Magneto treats those limits as unverified and blocks sharing and extraction by default.

---

## Deploying to a Local Isolated VM (VMPal Agent OS on macOS)

For a local VM, disable host file sharing, limit forwarding to localhost and enforce network isolation. `deploy/start-agentos.sh` supervises `clamd`, `freshclam`, `magneto serve`, `magneto queue:work`, and the `schedule:run` loop without requiring `systemd`:

1. Create an **Agent OS (`ubuntu:26.04`)** VM in VMPal with `internet: true`, 4 GB RAM (if using ClamAV), and forward host port `42080` → guest port `42080`.
2. Install `ffmpeg`, `yt-dlp`, `clamav`, `clamav-daemon`, and `ca-certificates` inside the VM, then unpack the Linux ARM64 binary + `public/` + `deploy/` into `/opt/magneto`.
3. Configure `/opt/magneto/.env` from the VM template. Set a unique `APP_KEY`, set `APP_URL=http://localhost:42080` and allow the service user to read the file. If forwarding requires listening on the guest interface, set `SERVER_HOST` to its address and restrict inbound access to the forwarder.
4. Set VMPal’s `startCommand` to `/opt/magneto/deploy/start-agentos.sh`. After the first migration, run `owner:code` as the service user inside the VM.

---

## Desktop App (`desktop/` — macOS, Windows, Linux)

Magneto includes a self-contained Electron desktop app (`desktop/`) for **macOS 13+, Windows, and Linux** that connects to either a local VM or a remote cloud server:

- **Live Local Download Tray:** Downloading files or streaming `Folder ZIP` archives to your computer opens a collapsible bottom-right download tray showing transferred bytes, percentage, live speed (MB/s), ETA, **Pause / Resume / Cancel**, native Dock/taskbar progress bar, **Show in Finder / Explorer**, and OS completion notifications.
- **Native Desktop UX:** Frameless dark `hiddenInset` titlebar on macOS, custom Magneto icons (`.icns`, `.ico`, `.png`), system tray / menu bar icon, live Dock transfer badge, and native OS notifications for finished transfers.
- **Native `magnet:` & `.torrent` Handling:** Clicking a `magnet:` link or opening a `.torrent` file launches Magneto straight into **+ New Transfer** with the link or inspected torrent file list preloaded.
- **Server Switcher & VMPal Auto-Start:** Defaults to `http://localhost:42080` (with optional background VMPal VM auto-start on macOS), or point it at an HTTPS cloud/Tailscale URL anytime via **Change Server URL… (`⌘,` / `Ctrl+,`)**.

```bash
# Install desktop dependencies & run in development
npm --prefix desktop ci
npm --prefix desktop start

# macOS: build Magneto.app (desktop/dist/mac-arm64/Magneto.app) or distributable .dmg
npm --prefix desktop run pack
npm --prefix desktop run dist:mac

# Windows: build NSIS installer (x64/arm64) + portable .exe
npm --prefix desktop run dist:win

# Linux: build AppImage + .deb (x64/arm64)
npm --prefix desktop run dist:linux
```

Desktop installers are built locally from source with the commands above. Pushing a version tag (e.g. `git tag v0.1.0 && git push origin v0.1.0`) builds and publishes the Linux server (`amd64`/`arm64`) bundles automatically via [`.github/workflows/release.yml`](.github/workflows/release.yml).

---

## AI Agents & Built-in MCP Server

`Magneto` desktop embeds a **23-tool Model Context Protocol (MCP) server** (powered by `@modelcontextprotocol/sdk`) over **both** transports:

1. **Streamable HTTP** (`http://127.0.0.1:42070/mcp`) — loopback-only (`127.0.0.1`), off by default, enabled in **AI Agents (MCP Server)…** while the desktop app is running.
2. **Stdio** (`<Magneto executable> --mcp`) — starts on demand from any MCP client (even while the GUI app is open) and automatically wakes your local VMPal VM on macOS if configured.

### Quick Setup

1. Inside `Magneto.app`, open **Settings → API Token → Generate API token**.
2. Click **Use for Desktop MCP**. The desktop uses [Electron safeStorage](https://www.electronjs.org/docs/latest/api/safe-storage) and keeps the token in memory when secure storage is unavailable. Use HTTPS for remote servers.
3. Prefer stdio for a single client. For HTTP, enable the listener in **Magneto → AI Agents (MCP Server)…**. Copy the generated configuration again after upgrading or rotating tokens. Protect that snippet as a secret. The HTTP credential is separate from the API token.
4. Both transports ask before changes, including sharing and deletion. A desktop session is required to approve. Connected clients still have broad read access. Give credentials only to trusted clients.

```json
{
  "mcpServers": {
    "magneto": {
      "url": "http://127.0.0.1:42070/mcp",
      "headers": { "Authorization": "Bearer <local client token>" }
    }
  }
}
```

### Exposed MCP Tools (23)

Both transports report whether each tool is read-only, can be destructive, is safe to repeat, and interacts with external systems. The six status, list, and search tools are read-only. Desktop asks for approval before sending any change to Magneto, even when a client ignores the hints.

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

Use a public HTTPS endpoint without redirects. Notifications use transfer IDs by default and omit file paths and raw errors. Configure the URL under **Settings → Notifications & Webhooks**. Magneto posts JSON with `X-Magneto-Event` (`transfer.completed`, `transfer.failed`, `transfer.quarantined`, or `transfer.test`) and, when a signing secret is configured, `X-Magneto-Signature: sha256=<hmac-sha256-hex>` over the raw request body. Payloads include `content` and `text` summary fields so Discord and Slack incoming webhooks work directly.

---

## Testing & Verification

```bash
go test -race ./...
go vet ./...
npm run types:check
npm run check
npm run build
```
