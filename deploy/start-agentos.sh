#!/usr/bin/env bash
set -euo pipefail

# Starts Magneto (web server, queue worker, RSS scheduler loop, and ClamAV)
# inside a VMPal Agent OS VM (which runs without systemd via VMPal startCommand).

APP_DIR="/opt/magneto"
DATA_DIR="/var/lib/magneto"
LOG_DIR="$DATA_DIR/logs"
RUN_DIR="/run/magneto"

mkdir -p "$DATA_DIR/vault" "$LOG_DIR" "$RUN_DIR"

if ! id -u magneto >/dev/null 2>&1; then
    useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin magneto
fi
find "$DATA_DIR" \( ! -user magneto -o ! -group magneto \) -exec chown -h magneto:magneto {} +
workers=$(sed -n 's/^MAGNETO_WORKER_CONCURRENCY=//p' "$APP_DIR/.env" | tail -1)
workers=${workers:-3}
[[ "$workers" =~ ^[1-9][0-9]*$ ]] || { echo "Invalid MAGNETO_WORKER_CONCURRENCY" >&2; exit 1; }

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
    local match="$2"
    local cmd="$3"
    local pidfile="$RUN_DIR/${name}.pid"

    if [ -f "$pidfile" ]; then
        local existing_pid
        existing_pid="$(cat "$pidfile" 2>/dev/null || true)"
        if [ -n "$existing_pid" ] && kill -0 "$existing_pid" 2>/dev/null && tr '\0' ' ' < "/proc/${existing_pid}/cmdline" 2>/dev/null | grep -qF "$match"; then
            return 0
        fi
        rm -f "$pidfile"
    fi

    if pgrep -f "$match" >/dev/null 2>&1; then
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

start_supervised "web" "magneto serve" "$APP_DIR/magneto serve"
start_supervised "worker" "magneto queue:work" "$APP_DIR/magneto queue:work --concurrency $workers"
start_supervised "scheduler" "schedule:run" "while true; do '$APP_DIR/magneto' schedule:run; sleep 60; done"

echo "Magneto services started (logs in $LOG_DIR)."
