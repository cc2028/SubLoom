#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_DIR="$ROOT_DIR/backend"

usage() {
  cat <<'EOF'
用法: ./run_backend.sh <build|start|test> [test|prod]

参数:
  action   build | start | test
  env      test | prod（默认: test）

示例:
  ./run_backend.sh build
  ./run_backend.sh start test
  ./run_backend.sh start prod
  ./run_backend.sh test
EOF
}

ACTION="${1:-}"
ENV_NAME="${2:-test}"

if [[ -z "$ACTION" ]]; then
  usage
  exit 1
fi

case "$ENV_NAME" in
  test|prod) ;;
  *)
    echo "[run_backend.sh] 不支持的环境: $ENV_NAME（仅支持 test 或 prod）" >&2
    exit 1
    ;;
esac

load_env_defaults() {
  local env_file="$BACKEND_DIR/env.$ENV_NAME"
  if [[ -f "$env_file" ]]; then
    while IFS= read -r line || [[ -n "$line" ]]; do
      line="${line#"${line%%[![:space:]]*}"}"
      [[ -z "$line" || "$line" == \#* ]] && continue
      local key="${line%%=*}"
      local val="${line#*=}"
      key="${key%"${key##*[![:space:]]}"}"
      if [[ -z "${!key+x}" ]]; then
        export "$key=$val"
      fi
    done < "$env_file"
  fi
  export APP_ENV="$ENV_NAME"
}

do_build() {
  local app_version="1.0.0"
  if [[ -f "$ROOT_DIR/VERSION" ]]; then
    app_version="$(tr -d '[:space:]' < "$ROOT_DIR/VERSION")"
  fi
  echo "[run_backend.sh] Building Go binary (env=$ENV_NAME, version=$app_version, CGO_ENABLED=0)..."
  mkdir -p "$BACKEND_DIR/bin"
  (
    cd "$BACKEND_DIR"
    CGO_ENABLED=0 go build -ldflags="-s -w -X backend/internal/config.Version=$app_version" -o bin/main .
  )
  echo "[run_backend.sh] Build complete: $BACKEND_DIR/bin/main"
}

case "$ACTION" in
  build)
    do_build
    ;;
  start)
    load_env_defaults
    if [[ ! -x "$BACKEND_DIR/bin/main" ]]; then
      do_build
    fi
    echo "[run_backend.sh] Starting backend (env=$ENV_NAME, port=${PORT:-7901}, db=${DB_PATH:-./data/sub.db})..."
    cd "$BACKEND_DIR"
    exec ./bin/main
    ;;
  test)
    echo "[run_backend.sh] Running Go tests..."
    cd "$BACKEND_DIR"
    CGO_ENABLED=0 go test -count=1 -v ./...
    ;;
  *)
    echo "[run_backend.sh] 未知命令: $ACTION" >&2
    usage
    exit 1
    ;;
esac
