#!/bin/bash
# 自分のworktreeの環境一式（フロントエンド・バックエンド・mock IdP・DB・Redis）を起動・停止する（ADR-049）。
# worktreeごとに番号（0〜9）を割り当て、各ポートを「既定値 + 番号 × 100」にする。
# 割り当てたポートは .dev-env/ports.env に保存し、mise.toml がそこから環境変数を読み込む。
# DB・Redisはworktreeごとのdocker composeプロジェクトで起動するため、データも分かれる。
#
# Usage: bash scripts/dev-env.sh <command>
#   ports   ポートを割り当て（割り当て済みならそのまま）、内容を出力する
#   up      環境一式を起動する。DBのマイグレーションも実行する
#   down    環境一式を停止する。DB・Redisのデータは残す
#   status  ポートと、各サーバーの状態を出力する
set -euo pipefail

MAX_SLOT=9
SLOT_STEP=100
# 既定値（番号0）のポート。順序は ports.env の出力順になる
PORT_NAMES=(WEB_PORT BACKEND_PORT MOCK_IDP_PORT E2E_WEB_PORT E2E_BACKEND_PORT E2E_MOCK_IDP_PORT DB_PORT REDIS_PORT)
PORT_DEFAULTS=(5173 8080 9400 4173 8081 9401 5432 6379)
COMPOSE_SERVICES=(postgres redis mock-idp)

ROOT=$(cd "$(git rev-parse --show-toplevel)" && pwd -P)
STATE_DIR="$ROOT/.dev-env"
PORTS_FILE="$STATE_DIR/ports.env"

die() {
  echo "ERROR: $*" >&2
  exit 1
}

usage() {
  sed -n '/^# Usage:/,/^set /p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//' >&2
  exit 2
}

read_slot() {
  # $1: ports.env のパス。割り当て済みの番号を出力する
  [[ -f "$1" ]] || return 0
  sed -n 's/^DEV_ENV_SLOT=\([0-9][0-9]*\)$/\1/p' "$1" | head -n 1
}

# メインのworktreeは既定のポート（番号0）にする。それ以外は、他のworktreeが使っていない最小の番号にする
allocate_slot() {
  local main_root path slot used=" "
  main_root=$(git worktree list --porcelain | sed -n '1s/^worktree //p')
  if [[ -d "$main_root" && "$(cd "$main_root" && pwd -P)" == "$ROOT" ]]; then
    echo 0
    return
  fi
  while IFS= read -r path; do
    [[ -d "$path" ]] || continue
    [[ "$(cd "$path" && pwd -P)" == "$ROOT" ]] && continue
    slot=$(read_slot "$path/.dev-env/ports.env")
    [[ -n "$slot" ]] && used="$used$slot "
  done < <(git worktree list --porcelain | sed -n 's/^worktree //p')
  for ((slot = 1; slot <= MAX_SLOT; slot++)); do
    if [[ "$used" != *" $slot "* ]]; then
      echo "$slot"
      return
    fi
  done
  die "worktreeに割り当てる番号（1〜${MAX_SLOT}）が空いていません。使っていないworktreeの .dev-env/ports.env を削除してください"
}

ensure_ports() {
  local slot i
  slot=$(read_slot "$PORTS_FILE")
  if [[ -z "$slot" ]]; then
    slot=$(allocate_slot)
    mkdir -p "$STATE_DIR"
    {
      echo "# scripts/dev-env.sh が生成した、このworktreeのポート（ADR-049）"
      echo "DEV_ENV_SLOT=$slot"
      for i in "${!PORT_NAMES[@]}"; do
        echo "${PORT_NAMES[$i]}=$((PORT_DEFAULTS[i] + slot * SLOT_STEP))"
      done
    } > "$PORTS_FILE"
  fi
}

in_env() {
  # mise.toml の [env]（.dev-env/ports.env を含む）を読み込んでコマンドを実行する
  (cd "$ROOT" && mise exec -- "$@")
}

port_of() {
  in_env printenv "$1"
}

pid_of() {
  # $1: サーバー名。起動中ならPIDを出力する
  local pid_file="$STATE_DIR/$1.pid" pid
  [[ -f "$pid_file" ]] || return 1
  pid=$(cat "$pid_file")
  if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
    echo "$pid"
    return 0
  fi
  return 1
}

assert_port_free() {
  # $1: サーバー名, $2: ポート。使用中なら、別のworktreeのサーバーと組み合わさるのを防ぐためエラーで止める
  local code=0
  curl -s -o /dev/null --max-time 2 "http://localhost:$2" || code=$?
  # 7: 接続できなかった（待ち受けているプロセスがない）
  [[ "$code" == 7 ]] || die "$1 のポート $2 は使用中です。別のworktreeの環境か、起動済みのサーバーを停止してください"
}

start_server() {
  # $1: サーバー名, $2: ヘルスチェックのURL, $3...: 起動するコマンド（ROOT で実行する）
  local name=$1 url=$2 log="$STATE_DIR/logs/$1.log" pid i
  shift 2
  (cd "$ROOT" && exec nohup "$@" > "$log" 2>&1) &
  pid=$!
  echo "$pid" > "$STATE_DIR/$name.pid"
  for ((i = 0; i < 180; i++)); do
    if ! kill -0 "$pid" 2>/dev/null; then
      tail -n 30 "$log" >&2
      die "$name が起動に失敗しました（ログ: $log）"
    fi
    if curl -fsS -o /dev/null --max-time 2 "$url" 2>/dev/null; then
      echo "$name: $url"
      return
    fi
    sleep 1
  done
  die "$name が180秒以内に起動しませんでした（ログ: $log）"
}

kill_tree() {
  # pnpm・mise の子プロセスとして動くサーバーも止めるため、子孫から順に止める
  local child
  for child in $(pgrep -P "$1" || true); do
    kill_tree "$child"
  done
  kill "$1" 2>/dev/null || true
}

stop_server() {
  local name=$1 pid i
  if pid=$(pid_of "$name"); then
    kill_tree "$pid"
    for ((i = 0; i < 10; i++)); do
      kill -0 "$pid" 2>/dev/null || break
      sleep 1
    done
    kill -9 "$pid" 2>/dev/null || true
    echo "$name: stopped"
  fi
  rm -f "$STATE_DIR/$name.pid"
}

cmd_ports() {
  ensure_ports
  grep -v '^#' "$PORTS_FILE"
}

cmd_up() {
  local name web_port backend_port
  ensure_ports
  for name in backend web; do
    if pid_of "$name" > /dev/null; then
      die "$name は起動済みです。先に 'bash scripts/dev-env.sh down' で停止してください"
    fi
  done
  web_port=$(port_of WEB_PORT)
  backend_port=$(port_of BACKEND_PORT)
  assert_port_free backend "$backend_port"
  assert_port_free web "$web_port"
  mkdir -p "$STATE_DIR/logs" "$STATE_DIR/bin"

  in_env docker compose up -d --wait "${COMPOSE_SERVICES[@]}"
  in_env make -C apps/backend migrate-up
  in_env go build -C apps/backend -o "$STATE_DIR/bin/server" ./cmd/server
  # バックエンドの待ち受けポートは PORT で渡す（ADR-048 決定4）
  start_server backend "http://localhost:$backend_port/health" \
    mise exec -C apps/backend -- env PORT="$backend_port" "$STATE_DIR/bin/server"
  start_server web "http://localhost:$web_port" mise exec -- pnpm --filter web dev
  echo "環境を起動しました: http://localhost:$web_port"
}

cmd_down() {
  stop_server web
  stop_server backend
  in_env docker compose stop "${COMPOSE_SERVICES[@]}"
}

cmd_status() {
  local name pid
  cmd_ports
  for name in backend web; do
    if pid=$(pid_of "$name"); then
      echo "$name: running (pid $pid)"
    else
      echo "$name: stopped"
    fi
  done
  in_env docker compose ps "${COMPOSE_SERVICES[@]}"
}

case "${1:-}" in
  ports) cmd_ports ;;
  up) cmd_up ;;
  down) cmd_down ;;
  status) cmd_status ;;
  *) usage ;;
esac
