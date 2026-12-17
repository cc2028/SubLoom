#!/bin/sh
set -eu

mkdir -p /data/data /data/logs /data/bin /app

for dir in data logs bin; do
  target="/app/${dir}"
  if [ -e "${target}" ] && [ ! -L "${target}" ]; then
    rm -rf "${target}"
  fi
  ln -sfn "/data/${dir}" "${target}"
done

BACKEND_PID=""
CADDY_PID=""

cleanup() {
  if [ -n "${CADDY_PID}" ] && kill -0 "${CADDY_PID}" 2>/dev/null; then
    kill -TERM "${CADDY_PID}" 2>/dev/null || true
  fi
  if [ -n "${BACKEND_PID}" ] && kill -0 "${BACKEND_PID}" 2>/dev/null; then
    kill -TERM "${BACKEND_PID}" 2>/dev/null || true
  fi
  wait "${CADDY_PID}" 2>/dev/null || true
  wait "${BACKEND_PID}" 2>/dev/null || true
}

trap 'cleanup; exit 0' TERM INT

/app/main &
BACKEND_PID=$!

caddy run --config /etc/caddy/Caddyfile --adapter caddyfile &
CADDY_PID=$!

while kill -0 "${BACKEND_PID}" 2>/dev/null && kill -0 "${CADDY_PID}" 2>/dev/null; do
  sleep 1
done

EXIT_CODE=1
if ! kill -0 "${BACKEND_PID}" 2>/dev/null; then
  wait "${BACKEND_PID}" || EXIT_CODE=$?
  echo "[entrypoint] backend exited with status ${EXIT_CODE}" >&2
else
  wait "${CADDY_PID}" || EXIT_CODE=$?
  echo "[entrypoint] caddy exited with status ${EXIT_CODE}" >&2
fi

cleanup
exit "${EXIT_CODE}"
