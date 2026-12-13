#!/usr/bin/env bash
set -euo pipefail

# Build Magneto on your Mac and deploy it to an Ubuntu VM (VMPal ARM64 or Droplet AMD64).
#
# Usage:
#   ./deploy/deploy-vm.sh ubuntu@192.168.64.5
#   ARCH=amd64 ./deploy/deploy-vm.sh root@your-droplet-ip
#   SSH_PORT=2222 ./deploy/deploy-vm.sh ubuntu@127.0.0.1

if [ $# -ne 1 ] || [[ "$1" == -* ]]; then
    echo "Usage: [RELEASE_TAG=vX.Y.Z] [ARCH=arm64|amd64] [SSH_PORT=22] $0 <user@host>" >&2
    exit 1
fi

TARGET="$1"
ARCH="${ARCH:-arm64}"
SSH_PORT="${SSH_PORT:-22}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

cd "$REPO_ROOT"

[[ "$ARCH" == amd64 || "$ARCH" == arm64 ]] || { echo "Unsupported architecture" >&2; exit 1; }
STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "$STAGE_DIR"' EXIT

if [[ -n "${RELEASE_TAG:-}" ]]; then
    [[ "$RELEASE_TAG" =~ ^v[0-9][a-zA-Z0-9._-]*$ ]] || { echo "Invalid release tag" >&2; exit 1; }
    REPO=eastechs/magneto
    BUNDLE="magneto-server-linux-${ARCH}.tar.gz"
    gh release download "$RELEASE_TAG" --repo "$REPO" --pattern "$BUNDLE" --dir "$STAGE_DIR"
    gh attestation verify "$STAGE_DIR/$BUNDLE" --repo "$REPO" \
        --signer-workflow "$REPO/.github/workflows/release.yml" --source-ref "refs/tags/$RELEASE_TAG"
    tar -xzf "$STAGE_DIR/$BUNDLE" -C "$STAGE_DIR"
else
    echo "==> Building frontend assets (npm run build)..."
    npm run build
    echo "==> Cross-compiling Linux/$ARCH binary..."
    CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build -ldflags="-s -w" -o "$STAGE_DIR/magneto" .
    cp -R "$REPO_ROOT/public" "$STAGE_DIR/public"
    rm -f "$STAGE_DIR/public/hot"
    cp -R "$REPO_ROOT/deploy" "$STAGE_DIR/deploy"
fi

echo "==> Uploading bundle to $TARGET (port $SSH_PORT)..."
REMOTE_DIR="$(ssh -p "$SSH_PORT" "$TARGET" 'mktemp -d /tmp/magneto-release.XXXXXXXXXX')"
[[ "$REMOTE_DIR" =~ ^/tmp/magneto-release\.[a-zA-Z0-9]{10}$ ]] || exit 1
tar -C "$STAGE_DIR" -cf - magneto public deploy | ssh -p "$SSH_PORT" "$TARGET" "tar -C '$REMOTE_DIR' -xf -"

echo "==> Running setup-vm.sh on $TARGET..."
ssh -t -p "$SSH_PORT" "$TARGET" "bash '$REMOTE_DIR/deploy/setup-vm.sh' '$REMOTE_DIR' && rm -rf '$REMOTE_DIR'"

echo "==> Done! Use the HTTPS proxy or an SSH tunnel to 127.0.0.1:42080."
