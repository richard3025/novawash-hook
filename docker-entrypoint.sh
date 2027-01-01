#!/bin/sh
# 支持 PUID / PGID（LinuxServer 风格）：
#   PUID=0 PGID=0        → 以 root 运行
#   PUID=1000 PGID=1000  → 以指定 uid:gid 运行，并自动 chown 日志目录
set -e

PUID="${PUID:-0}"
PGID="${PGID:-0}"

if [ "$PUID" = "0" ]; then
    exec /usr/local/bin/novawash-hook
fi

# 建立/修正运行用户
if ! getent group "$PGID" >/dev/null 2>&1; then
    addgroup -g "$PGID" app >/dev/null 2>&1 || true
fi
GRP="$(getent group "$PGID" | cut -d: -f1)"
if [ -z "$GRP" ]; then GRP="app"; fi

if ! getent passwd "$PUID" >/dev/null 2>&1; then
    adduser -D -H -u "$PUID" -G "$GRP" app >/dev/null 2>&1 || true
fi

# 日志目录归属，避免 permission denied
LOG_DIR="$(dirname "${LOG_FILE:-/logs/novawash-hook.log}")"
mkdir -p "$LOG_DIR" 2>/dev/null || true
chown -R "$PUID:$PGID" "$LOG_DIR" 2>/dev/null || true

exec su-exec "$PUID:$PGID" /usr/local/bin/novawash-hook
