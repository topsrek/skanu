#!/usr/bin/env bash
# Baut kb und app und startet beide lokal: kb auf 127.0.0.1:8081, app auf :8080.
# Protokolle liegen in data/logs/. Aufruf: scripts/dev.sh [start|stop|restart|status]
set -u
cd "$(dirname "$0")/.."
ROOT="$(pwd)"
export PATH="$HOME/sdk/go/bin:/c/Users/Topsrek/sdk/go/bin:$PATH"
export CGO_ENABLED=0
mkdir -p data/logs data/bin data/kb data/app

if [ -f .env ]; then set -a; . ./.env; set +a; fi

stop() {
  for name in skanu-app skanu-kb; do
    if command -v taskkill >/dev/null 2>&1; then
      taskkill //F //IM "$name.exe" >/dev/null 2>&1 || true
    else
      pkill -f "data/bin/$name" >/dev/null 2>&1 || true
    fi
  done
  sleep 1
}

build() {
  (cd kb && go build -o "$ROOT/data/bin/skanu-kb.exe.new" ./cmd/kb) || { echo "kb baut nicht"; return 1; }
  (cd app && go build -o "$ROOT/data/bin/skanu-app.exe.new" ./cmd/skanu) || { echo "app baut nicht"; return 1; }
}

start() {
  mv -f data/bin/skanu-kb.exe.new data/bin/skanu-kb.exe
  mv -f data/bin/skanu-app.exe.new data/bin/skanu-app.exe
  KB_ADDR="${KB_ADDR:-127.0.0.1:8081}" KB_DATA="${KB_DATA:-$ROOT/data/kb}" \
    nohup data/bin/skanu-kb.exe >> data/logs/kb.log 2>&1 &
  sleep 1
  SKANU_ADDR="${SKANU_ADDR:-:8080}" SKANU_DATA="${SKANU_DATA:-$ROOT/data/app}" \
    SKANU_KB_URL="${SKANU_KB_URL:-http://127.0.0.1:8081}" SKANU_WEB_DIR="${SKANU_WEB_DIR:-$ROOT/web/dist}" \
    nohup data/bin/skanu-app.exe >> data/logs/app.log 2>&1 &
  sleep 2
  status
}

status() {
  echo "kb:  $(curl -s -m 3 http://127.0.0.1:8081/healthz || echo 'antwortet nicht')"
  echo "app: $(curl -s -m 3 http://127.0.0.1:8080/api/health || echo 'antwortet nicht')"
}

case "${1:-restart}" in
  stop) stop ;;
  status) status ;;
  start|restart) build && stop && start ;;
  *) echo "Aufruf: $0 [start|stop|restart|status]"; exit 2 ;;
esac
