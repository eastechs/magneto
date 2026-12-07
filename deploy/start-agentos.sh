#!/usr/bin/env bash
set -euo pipefail

# Starts Magneto (web server, queue worker, RSS scheduler loop, and ClamAV)
# inside a VMPal Agent OS VM (which runs without systemd via VMPal startCommand).

APP_DIR="/opt/magneto"
DATA_DIR="/var/lib/magneto"
LOG_DIR="$DATA_DIR/logs"
RUN_DIR="$DATA_DIR/run"

mkdir -p "$DATA_DIR/vault" "$LOG_DIR" "$RUN_DIR"

if ! id -u magneto >/dev/null 2>&1; then
    useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin magneto
fi
chown -R magneto:magneto "$DATA_DIR"

# Start ClamAV daemon if installed and not already running...
if command -v clamd >/dev/null 2>&1; then
    mkdir -p /var/run/clamav /var/log/clamav
    chown -R clamav:clamav /var/run/clamav /var/log/clamav 2>/dev/null || true
    if ! pgrep -x clamd >/dev/null 2>&1; then
        nohup /usr/sbin/clamd --foreground=true </dev/null >>"$LOG_DIR/clamd.log" 2>&1 &
    fi
    if command -v freshclam >/dev/null 2>&1 && ! pgrep -x freshclam >/dev/null 2>&1; then
        nohup /usr/bin/freshclam -d --foreground=true </dev/null >>"$LOG_DIR/freshclam.log" 2>&1 &
    fi
fi

# Run pending database migrations before starting app processes...
su -s /bin/sh magneto -c "cd '$APP_DIR' && '$APP_DIR/magneto' migrate --force" >>"$LOG_DIR/migrate.log" 2>&1

start_supervised() {
    local name="$1"
    local cmd="$2"
    local pidfile="$RUN_DIR/${name}.pid"

    if [ -f "$pidfile" ] && kill -0 "$(cat "$pidfile")" 2>/dev/null; then
        return 0
    fi

    nohup /bin/sh -c "
        while true; do
            su -s /bin/sh magneto -c \"cd '$APP_DIR' && $cmd\" >>'$LOG_DIR/${name}.log' 2>&1 || true
            sleep 3
        done
    " </dev/null >/dev/null 2>&1 &
    echo $! > "$pidfile"
}

start_supervised "web" "$APP_DIR/magneto serve"
start_supervised "worker" "$APP_DIR/magneto queue:work --concurrency 3"
start_supervised "scheduler" "while true; do '$APP_DIR/magneto' schedule:run; sleep 60; done"

echo "Magneto services started (logs in $LOG_DIR)."
