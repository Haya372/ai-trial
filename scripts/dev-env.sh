#!/bin/bash
# 自分のworktreeの環境一式（フロントエンド・バックエンド・mock IdP・DB・Redis）を起動・停止する（ADR-049）。
# worktreeごとに番号（0〜99）を割り当てる。番号0は既定のポートを使い、番号1以降は
# 「20000 + 番号 × 100」から始まる100個のポートのブロックを、アプリごとのオフセットで使う。
# 割り当てたポートは .dev-env/ports.env に保存し、mise.toml がそこから環境変数を読み込む。
# DB・Redisはworktreeごとのdocker composeプロジェクトで起動するため、データも分かれる。
#
# Usage: bash scripts/dev-env.sh <command>
#   ports   ポートを割り当て（割り当て済みならそのまま）、内容を出力する
#   up      環境一式を起動する。DBのマイグレーションも実行する
#   down    環境一式を停止する。DB・Redisのデータは残す
#   status  ポートと、各サーバーの状態を出力する
#   restart-backend  バックエンドだけをビルドし直して起動し直す（Goのコードを変えた後に使う）
#   names   割り当てるポートの環境変数名を出力する
set -euo pipefail

BLOCK_BASE=20000
BLOCK_SIZE=100
MAX_SLOT=99
# worktreeごとに割り当てるポート（ADR-049）。「環境変数 番号0のポート ブロック内のオフセット」の形で書く。
# アプリを追加するときは、ここに1行追加し、mise.toml の [env] にも番号0のポートを既定値として書く。
# オフセットは 0〜(BLOCK_SIZE - 1) の使われていない値にする。既存の行のオフセットは変えない
# （割り当て済みのworktreeのポートが変わるため）
PORTS=(
  "WEB_PORT 5173 0"
  "BACKEND_PORT 8080 1"
  "MOCK_IDP_PORT 9400 2"
  "DB_PORT 5432 6"
  "REDIS_PORT 6379 7"
)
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

port_for_slot() {
  # $1: 番号, $2: 番号0のポート, $3: ブロック内のオフセット
  if [[ "$1" == 0 ]]; then
    echo "$2"
  else
    echo $((BLOCK_BASE + $1 * BLOCK_SIZE + $3))
  fi
}

# 番号を割り当て、ports.env にない変数を補う。アプリを追加する前に作られた ports.env にも
# 新しいポートを書き足すため、割り当て済みでも毎回確かめる。編集済みの値は変えない。
# miseのコマンドのたびに並列に呼ばれるため、一時ファイルで内容を作ってから置き換え、
# 読む側が書き込み途中の内容を見ないようにする
ensure_ports() {
  local slot entry name default offset tmp
  slot=$(read_slot "$PORTS_FILE")
  mkdir -p "$STATE_DIR"
  tmp=$(mktemp "$STATE_DIR/ports.env.XXXXXX")
  if [[ -n "$slot" ]]; then
    cat "$PORTS_FILE" > "$tmp"
  else
    slot=$(allocate_slot) || { rm -f "$tmp"; exit 1; }
    {
      echo "# scripts/dev-env.sh が生成した、このworktreeのポート（ADR-049）"
      echo "DEV_ENV_SLOT=$slot"
    } > "$tmp"
  fi
  # 手で編集して最終行の改行がなくなっていると、追記した行がつながるため改行を足す
  if [[ -s "$tmp" && -n "$(tail -c 1 "$tmp")" ]]; then
    echo >> "$tmp"
  fi
  for entry in "${PORTS[@]}"; do
    read -r name default offset <<< "$entry"
    grep -q "^$name=" "$tmp" || echo "$name=$(port_for_slot "$slot" "$default" "$offset")" >> "$tmp"
  done
  # docker compose のプロジェクト名の既定はディレクトリ名のため、別のリポジトリに同じ名前のディレクトリが
  # あるとコンテナとデータを共有してしまう。番号0は既存のコンテナとデータを使い続けるため既定のままにする
  if [[ "$slot" != 0 ]] && ! grep -q '^COMPOSE_PROJECT_NAME=' "$tmp"; then
    echo "COMPOSE_PROJECT_NAME=ai-trial-$slot" >> "$tmp"
  fi
  if cmp -s "$tmp" "$PORTS_FILE"; then
    rm -f "$tmp"
  else
    mv -f "$tmp" "$PORTS_FILE"
  fi
}

in_env() {
  # mise.toml の [env]（.dev-env/ports.env を含む）を読み込んでコマンドを実行する
  (cd "$ROOT" && mise exec -- "$@")
}

port_of() {
  in_env printenv "$1"
}

process_start() {
  # $1: PID。プロセスの開始時刻を出力する。PIDが再利用されても、開始時刻で別のプロセスと区別できる
  # macOS の ps は列の幅まで空白で埋めるが、PIDファイルを読む read は末尾の空白を落とすため、
  # 比べられるよう末尾の空白を除く
  ps -o lstart= -p "$1" 2>/dev/null | sed 's/[[:space:]]*$//'
}

record_pid() {
  # $1: サーバー名, $2: PID
  printf '%s\n%s\n' "$2" "$(process_start "$2")" > "$STATE_DIR/$1.pid"
}

pid_of() {
  # $1: サーバー名。このスクリプトが起動したプロセスが動いていればPIDを出力する
  # PIDファイルは再起動の後にも残るため、PIDだけでなく開始時刻も一致するか確かめる
  local pid_file="$STATE_DIR/$1.pid" pid started
  [[ -f "$pid_file" ]] || return 1
  { read -r pid; read -r started; } < "$pid_file" || true
  if [[ -n "$pid" && -n "$started" && "$(process_start "$pid")" == "$started" ]]; then
    echo "$pid"
    return 0
  fi
  # Claude Code のサンドボックスでは ps を実行できず、動いているかを判断できない。
  # そのまま消すと、動いているサーバーを down で止められなくなるため残す
  ps -o pid= -p $$ > /dev/null 2>&1 || return 1
  rm -f "$pid_file"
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
  record_pid "$name" "$pid"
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
    rm -f "$STATE_DIR/$name.pid"
  fi
  # 見つからなかった場合のPIDファイルの扱い（消すか残すか）は pid_of が決める
}

cmd_ports() {
  ensure_ports
  grep -v '^#' "$PORTS_FILE"
}

build_backend() {
  # マイグレーションも適用する。Goの変更にマイグレーションの追加が含まれることがあるため
  in_env make -C apps/backend migrate-up
  in_env go build -C apps/backend -o "$STATE_DIR/bin/server" ./cmd/server
}

run_backend() {
  local backend_port
  backend_port=$(port_of BACKEND_PORT)
  # バックエンドの待ち受けポートは PORT で渡す（ADR-049 決定8）
  start_server backend "http://localhost:$backend_port/health" \
    mise exec -C apps/backend -- env PORT="$backend_port" "$STATE_DIR/bin/server"
}

cmd_up() {
  local name web_port
  ensure_ports
  for name in backend web; do
    if pid_of "$name" > /dev/null; then
      die "$name は起動済みです。先に 'bash scripts/dev-env.sh down' で停止してください"
    fi
  done
  web_port=$(port_of WEB_PORT)
  assert_port_free backend "$(port_of BACKEND_PORT)"
  assert_port_free web "$web_port"
  mkdir -p "$STATE_DIR/logs" "$STATE_DIR/bin"

  in_env docker compose up -d --wait "${COMPOSE_SERVICES[@]}"
  build_backend
  # 途中で失敗したときに、起動済みのサーバーがポートを使ったまま残らないよう止める
  trap 'stop_server web; stop_server backend' EXIT
  run_backend
  start_server web "http://localhost:$web_port" mise exec -- pnpm --filter web dev
  trap - EXIT
  echo "環境を起動しました: http://localhost:$web_port"
}

# 起動済みのバックエンドは up の時点のバイナリのままで、E2Eテストもそれを使い回すため、
# Goのコードを変えた後はこれで作り直す。ビルドに失敗した場合は、動いているバックエンドを止めない
cmd_restart_backend() {
  ensure_ports
  mkdir -p "$STATE_DIR/logs" "$STATE_DIR/bin"
  build_backend
  stop_server backend
  assert_port_free backend "$(port_of BACKEND_PORT)"
  run_backend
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

# テストから関数を読み込めるよう、source されたときは実行しない
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  case "${1:-}" in
    ports) cmd_ports ;;
    up) cmd_up ;;
    down) cmd_down ;;
    status) cmd_status ;;
    restart-backend) cmd_restart_backend ;;
    names) printf '%s\n' "${PORTS[@]%% *}" ;;
    *) usage ;;
  esac
fi
