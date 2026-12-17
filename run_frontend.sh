#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FRONTEND_DIR="$ROOT_DIR/frontend"

usage() {
  cat <<'EOF'
用法: ./run_frontend.sh <build|start|test> [test|prod]

参数:
  action   build | start | test
  env      test | prod（默认: test）

示例:
  ./run_frontend.sh build test
  ./run_frontend.sh build prod
  ./run_frontend.sh start        # 默认 test 环境，Vite 开发服务器监听 :7902
  ./run_frontend.sh start prod   # prod 环境，Vite preview 监听 :7902
  ./run_frontend.sh test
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
    echo "[run_frontend.sh] 不支持的环境: $ENV_NAME（仅支持 test 或 prod）" >&2
    exit 1
    ;;
esac

ensure_deps() {
  if [[ ! -d "$FRONTEND_DIR/node_modules" ]]; then
    echo "[run_frontend.sh] Installing frontend dependencies..."
    (cd "$FRONTEND_DIR" && pnpm install)
  fi
}

do_build() {
  ensure_deps
  echo "[run_frontend.sh] Building frontend (mode=$ENV_NAME)..."
  (
    cd "$FRONTEND_DIR"
    pnpm exec tsc --noEmit
    pnpm exec vite build --mode "$ENV_NAME"
  )
  echo "[run_frontend.sh] Build complete: $FRONTEND_DIR/bin"
}

case "$ACTION" in
  build)
    do_build
    ;;
  start)
    ensure_deps
    if [[ "$ENV_NAME" == "test" ]]; then
      echo "[run_frontend.sh] Starting Vite dev server (mode=test, port=7902)..."
      cd "$FRONTEND_DIR"
      exec pnpm exec vite --mode test --host 0.0.0.0 --port 7902
    else
      if [[ ! -d "$FRONTEND_DIR/bin" ]]; then
        do_build
      fi
      echo "[run_frontend.sh] Starting Vite preview server (mode=prod, port=7902)..."
      cd "$FRONTEND_DIR"
      exec pnpm exec vite preview --mode prod --host 0.0.0.0 --port 7902
    fi
    ;;
  test)
    ensure_deps
    echo "[run_frontend.sh] Running TypeScript typecheck..."
    cd "$FRONTEND_DIR"
    pnpm typecheck
    ;;
  *)
    echo "[run_frontend.sh] 未知命令: $ACTION" >&2
    usage
    exit 1
    ;;
esac
