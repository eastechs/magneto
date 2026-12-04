# Magneto

A self-hosted put.io-style download manager built with **Laravel for Go**, **Inertia v3**, **React**, and **Tailwind CSS**.

## Features

- **Embedded Download Engine (`downloader/`):** Downloads `magnet:` links, `.torrent` files (via `github.com/anacrolix/torrent` with DHT & PEX, seeding disabled by default), direct HTTP/HTTPS file URLs, and direct uploads.
- **Pure-Go Archive Extraction (`vault/`):** Automatically extracts `.zip`, `.tar`, `.tar.gz`/`.tgz`, `.tar.bz2`, `.tar.xz`, `.tar.zst`, `.7z`, and `.rar` archives into directories (with per-transfer toggle and manual extract in the file browser) using `github.com/mholt/archives`, protected against zip-slip path traversal.
- **Pluggable Threat Scanner (`scanner/`):** Implements `scanner.Scanner` so you can drop in ClamAV, VirusTotal, or custom scanners later by setting `MAGNETO_SCANNER_DRIVER`. Infected transfers are automatically quarantined and blocked from extraction.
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

## Deploying to a DigitalOcean Droplet

1. **Build the frontend and Linux binary locally (or on the Droplet):**

   ```bash
   npm run build
   GOOS=linux GOARCH=amd64 go build -o magneto .
   ```

2. **Copy `magneto`, `public/build`, and `.env` to your Droplet** (e.g. `/opt/magneto`), setting:

   ```ini
   APP_ENV=production
   APP_DEBUG=false
   APP_URL=https://magneto.yourdomain.com
   DATABASE_URL=sqlite:/var/lib/magneto/magneto.sqlite
   MAGNETO_STORAGE_PATH=/mnt/volume/magneto
   MAGNETO_ALLOW_SEEDING=false
   MAGNETO_SCANNER_DRIVER=noop
   ```

3. **Run migrations & start both web + queue worker under systemd:**

   ```bash
   ./magneto migrate
   # Optional: create owner user via CLI instead of web first-run setup
   ./magneto user:create --name="Dave" --email="you@example.com" --password="your-strong-password"
   ```

   - Web service: `/opt/magneto/magneto serve` (reverse-proxied behind Caddy or Nginx with HTTPS)
   - Worker service: `/opt/magneto/magneto queue:work`
   - Open TCP/UDP port `42069` (or your `MAGNETO_TORRENT_PORT`) on the Droplet firewall for BitTorrent DHT/peers.

## Verification Commands

```bash
go test -race ./...
go vet ./...
npm run types:check
npm run check
npm run build
```
