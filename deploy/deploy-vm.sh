#!/usr/bin/env bash
set -euo pipefail

# Build Magneto on your Mac and deploy it to an Ubuntu VM (VMPal ARM64 or Droplet AMD64).
#
# Usage:
#   ./deploy/deploy-vm.sh ubuntu@192.168.64.5
#   ARCH=amd64 ./deploy/deploy-vm.sh root@your-droplet-ip
#   SSH_PORT=2222 ./deploy/deploy-vm.sh ubuntu@127.0.0.1

if [ $# -lt 1 ]; then
    echo "Usage: [ARCH=arm64|amd64] [SSH_PORT=22] $0 <user@host>" >&2
    exit 1
fi

TARGET="$1"
ARCH="${ARCH:-arm64}"
SSH_PORT="${SSH_PORT:-22}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST_DIR="$REPO_ROOT/dist"

cd "$REPO_ROOT"

echo "==> Building frontend assets (npm run build)..."
npm run build

echo "==> Cross-compiling Linux/$ARCH binary..."
mkdir -p "$DIST_DIR"
CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build -ldflags="-s -w" -o "$DIST_DIR/magneto" .

echo "==> Packaging release bundle..."
STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "$STAGE_DIR"' EXIT
cp "$DIST_DIR/magneto" "$STAGE_DIR/magneto"
cp -R "$REPO_ROOT/public" "$STAGE_DIR/public"
rm -f "$STAGE_DIR/public/hot"
cp -R "$REPO_ROOT/deploy" "$STAGE_DIR/deploy"

echo "==> Uploading bundle to $TARGET (port $SSH_PORT)..."
ssh -p "$SSH_PORT" "$TARGET" "rm -rf /tmp/magneto-release && mkdir -p /tmp/magneto-release"
tar -C "$STAGE_DIR" -cf - . | ssh -p "$SSH_PORT" "$TARGET" "tar -C /tmp/magneto-release -xf -"

echo "==> Running setup-vm.sh on $TARGET..."
ssh -t -p "$SSH_PORT" "$TARGET" "chmod +x /tmp/magneto-release/deploy/setup-vm.sh && /tmp/magneto-release/deploy/setup-vm.sh /tmp/magneto-release && rm -rf /tmp/magneto-release"

echo "==> Done! Open http://127.0.0.1:42080 (if port-forwarded) or http://<vm-ip>:42080"
