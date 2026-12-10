#!/usr/bin/env bash
set -euo pipefail

# Idempotent setup script run inside the Ubuntu VM (VMPal or DigitalOcean Droplet).
# Expects the release files (magneto binary, public/, deploy/) in /tmp/magneto-release.

RELEASE_DIR="${1:-/tmp/magneto-release}"
APP_DIR="/opt/magneto"
DATA_DIR="/var/lib/magneto"

if ! id -u magneto >/dev/null 2>&1; then
    echo "==> Creating system user 'magneto'..."
    sudo useradd --system --home "$APP_DIR" --shell /usr/sbin/nologin magneto
fi

echo "==> Preparing directories..."
sudo mkdir -p "$APP_DIR" "$DATA_DIR/vault"

echo "==> Stopping services if running..."
sudo systemctl stop magneto-worker magneto-web 2>/dev/null || true

echo "==> Installing binary and frontend assets..."
sudo install -m 0755 "$RELEASE_DIR/magneto" "$APP_DIR/magneto"
sudo rm -rf "$APP_DIR/public"
sudo cp -R "$RELEASE_DIR/public" "$APP_DIR/public"

if [ ! -f "$APP_DIR/.env" ]; then
    echo "==> Creating initial .env from template..."
    sudo cp "$RELEASE_DIR/deploy/env.vm.example" "$APP_DIR/.env"
    sudo chmod 0600 "$APP_DIR/.env"
fi

sudo chown -R magneto:magneto "$APP_DIR" "$DATA_DIR"

if sudo -u magneto grep -qE '^APP_KEY=$' "$APP_DIR/.env"; then
    echo "==> Generating APP_KEY..."
    sudo -u magneto bash -c "cd '$APP_DIR' && ./magneto key:generate"
fi

echo "==> Running database migrations..."
sudo -u magneto bash -c "cd '$APP_DIR' && ./magneto migrate --force"

echo "==> Installing systemd unit files..."
sudo cp "$RELEASE_DIR/deploy/magneto-web.service" /etc/systemd/system/magneto-web.service
sudo cp "$RELEASE_DIR/deploy/magneto-worker.service" /etc/systemd/system/magneto-worker.service
sudo cp "$RELEASE_DIR/deploy/magneto-scheduler.service" /etc/systemd/system/magneto-scheduler.service
sudo cp "$RELEASE_DIR/deploy/magneto-scheduler.timer" /etc/systemd/system/magneto-scheduler.timer
sudo systemctl daemon-reload
sudo systemctl enable magneto-web magneto-worker magneto-scheduler.timer
sudo systemctl restart magneto-web magneto-worker magneto-scheduler.timer

SERVER_PORT="$(sudo -u magneto awk -F= '/^SERVER_PORT=/ { port=$2 } END { gsub(/[[:space:]]/, "", port); print port }' "$APP_DIR/.env")"
SERVER_PORT="${SERVER_PORT:-42080}"

echo "==> Waiting for health check on http://127.0.0.1:${SERVER_PORT}/up ..."
for i in $(seq 1 15); do
    if curl -fsS "http://127.0.0.1:${SERVER_PORT}/up" >/dev/null 2>&1; then
        echo "==> Magneto is up and healthy!"
        sudo systemctl --no-pager --lines=0 status magneto-web magneto-worker | grep -E 'Loaded:|Active:' || true
        exit 0
    fi
    sleep 1
done

echo "WARNING: Health check did not respond within 15s. Check logs with:"
echo "  sudo journalctl -u magneto-web -u magneto-worker -n 50"
exit 1
