#!/bin/bash
# dev-env.sh のポートの割り当てを、一時ディレクトリに作ったgitリポジトリとworktreeで検証する。
# サーバーの起動・停止（up/down）はDockerとポートの待ち受けが必要なため、ここでは検証しない。
# Usage: bash scripts/dev-env.test.sh
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
DEV_ENV="$SCRIPT_DIR/dev-env.sh"
DEV_ENV_PORTS="$SCRIPT_DIR/dev-env-ports.sh"
WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/dev-env-test.XXXXXX")
trap 'rm -rf "$WORK_DIR"' EXIT

failures=0
ng() {
  echo "NG: $1"
  failures=$((failures + 1))
}

git_quiet() {
  git -c user.name=test -c user.email=test@example.com "$@" >/dev/null 2>&1
}

MAIN="$WORK_DIR/main"
mkdir -p "$MAIN"
git_quiet -C "$MAIN" init
git_quiet -C "$MAIN" commit --allow-empty -m init

add_worktree() {
  # $1: worktreeのディレクトリ名
  git_quiet -C "$MAIN" worktree add --detach "$WORK_DIR/$1"
}

run_ports() {
  # $1: worktreeのディレクトリ。標準出力に割り当てたポートを出す
  (cd "$1" && bash "$DEV_ENV" ports)
}

assert_ports() {
  # $1: テスト名, $2: worktreeのディレクトリ, $3...: 出力に含まれるべき行
  local name=$1 dir=$2 out got=0 line missing=""
  shift 2
  out=$(run_ports "$dir" 2>&1) || got=$?
  for line in "$@"; do
    grep -qxF "$line" <<< "$out" || missing="$missing $line"
  done
  if [[ "$got" == 0 && -z "$missing" ]]; then
    echo "ok: $name"
  else
    ng "$name (expected exit 0, got $got, missing:${missing:- none})"
    echo "  output: $out"
  fi
}

assert_ports "メインのworktreeには既定のポートを割り当てる" "$MAIN" \
  DEV_ENV_SLOT=0 WEB_PORT=5173 BACKEND_PORT=8080 MOCK_IDP_PORT=9400 \
  DB_PORT=5432 REDIS_PORT=6379

add_worktree wt1
assert_ports "番号1のworktreeには20100から始まるポートのブロックを割り当てる" "$WORK_DIR/wt1" \
  DEV_ENV_SLOT=1 WEB_PORT=20100 BACKEND_PORT=20101 MOCK_IDP_PORT=20102 \
  DB_PORT=20106 REDIS_PORT=20107 COMPOSE_PROJECT_NAME=ai-trial-1

# E2Eテストは開発サーバーと同じポートを使うため（ADR-049）、E2E用のポートは割り当てない
if ! run_ports "$MAIN" | grep -q '^E2E_'; then
  echo "ok: E2E用のポートは割り当てない"
else
  ng "E2E用のポートは割り当てない"
fi

# 番号0は、既存のコンテナとデータを使い続けられるよう、docker compose の既定（ディレクトリ名）のままにする
if ! run_ports "$MAIN" | grep -q '^COMPOSE_PROJECT_NAME='; then
  echo "ok: メインのworktreeには COMPOSE_PROJECT_NAME を設定しない"
else
  ng "メインのworktreeには COMPOSE_PROJECT_NAME を設定しない"
fi

if [[ -f "$WORK_DIR/wt1/.dev-env/ports.env" ]] && grep -qxF DEV_ENV_SLOT=1 "$WORK_DIR/wt1/.dev-env/ports.env"; then
  echo "ok: 割り当てたポートをworktreeの .dev-env/ports.env に保存する"
else
  ng "割り当てたポートをworktreeの .dev-env/ports.env に保存する"
fi

add_worktree wt2
assert_ports "使われていない番号のうち最小のものを割り当てる" "$WORK_DIR/wt2" DEV_ENV_SLOT=2 WEB_PORT=20200

assert_ports "割り当て済みのworktreeでは同じポートを返す" "$WORK_DIR/wt1" DEV_ENV_SLOT=1 WEB_PORT=20100

# アプリを追加した後、追加前に作られた ports.env に足りない変数を補う
grep -v '^REDIS_PORT=' "$WORK_DIR/wt1/.dev-env/ports.env" > "$WORK_DIR/ports.env.tmp"
mv "$WORK_DIR/ports.env.tmp" "$WORK_DIR/wt1/.dev-env/ports.env"
assert_ports "ports.env に足りない変数を、割り当て済みの番号から補う" "$WORK_DIR/wt1" DEV_ENV_SLOT=1 REDIS_PORT=20107
if grep -qxF REDIS_PORT=20107 "$WORK_DIR/wt1/.dev-env/ports.env"; then
  echo "ok: 補った変数を ports.env に保存する"
else
  ng "補った変数を ports.env に保存する"
fi

# 手で編集して最終行の改行がなくなった ports.env に追記しても、行がつながらない
printf '%s' "$(grep -v '^REDIS_PORT=' "$WORK_DIR/wt1/.dev-env/ports.env")" > "$WORK_DIR/ports.env.tmp"
mv "$WORK_DIR/ports.env.tmp" "$WORK_DIR/wt1/.dev-env/ports.env"
assert_ports "最終行に改行がない ports.env に追記しても行がつながらない" "$WORK_DIR/wt1" DB_PORT=20106 REDIS_PORT=20107

# 編集したポートは上書きしない
sed 's/^WEB_PORT=.*/WEB_PORT=30000/' "$WORK_DIR/wt1/.dev-env/ports.env" > "$WORK_DIR/ports.env.tmp"
mv "$WORK_DIR/ports.env.tmp" "$WORK_DIR/wt1/.dev-env/ports.env"
assert_ports "ports.env で編集したポートはそのまま使う" "$WORK_DIR/wt1" WEB_PORT=30000

rm -rf "$WORK_DIR/wt1/.dev-env"
add_worktree wt3
assert_ports "空いた番号を再利用する" "$WORK_DIR/wt3" DEV_ENV_SLOT=1

rm -rf "$WORK_DIR/wt2"
add_worktree wt4
assert_ports "ディレクトリが削除されたworktreeがあっても割り当てられる" "$WORK_DIR/wt4" DEV_ENV_SLOT=2

web_port_after_source() {
  # $1: ディレクトリ。dev-env-ports.sh を読み込んだ後の WEB_PORT を出力する（設定されなければ unset）
  (cd "$1" && unset WEB_PORT && bash -c 'source "$0"; printenv WEB_PORT || echo unset' "$DEV_ENV_PORTS")
}

# mise.toml の _.source から読み込むと、まだ番号がないworktreeにも割り当ててから環境変数にする
add_worktree wt-mise
out=$(web_port_after_source "$WORK_DIR/wt-mise" 2>&1) && got=0 || got=$?
if [[ "$got" == 0 && "$out" == 20300 ]] && grep -qxF DEV_ENV_SLOT=3 "$WORK_DIR/wt-mise/.dev-env/ports.env"; then
  echo "ok: dev-env-ports.sh は番号を割り当ててからポートを環境変数にする"
else
  ng "dev-env-ports.sh は番号を割り当ててからポートを環境変数にする (got $got)"
  echo "  output: $out"
fi

# miseのコマンドを並列に実行しても、書き込み途中の ports.env を読まない
add_worktree wt-parallel
for ((i = 0; i < 20; i++)); do
  web_port_after_source "$WORK_DIR/wt-parallel" > "$WORK_DIR/parallel-$i.out" 2>&1 &
done
wait
bad=$(grep -L -x 20400 "$WORK_DIR"/parallel-*.out || true)
if [[ -z "$bad" ]]; then
  echo "ok: 並列に読み込んでも、すべてのプロセスが割り当てたポートを読む"
else
  ng "並列に読み込んでも、すべてのプロセスが割り当てたポートを読む ($(wc -l <<< "$bad") 件が別の値)"
  cat "$(head -n 1 <<< "$bad")"
fi
if [[ "$(grep -c '^WEB_PORT=' "$WORK_DIR/wt-parallel/.dev-env/ports.env")" == 1 ]]; then
  echo "ok: 並列に割り当てても、ports.env に同じ変数を重ねて書かない"
else
  ng "並列に割り当てても、ports.env に同じ変数を重ねて書かない"
  cat "$WORK_DIR/wt-parallel/.dev-env/ports.env"
fi

mkdir -p "$WORK_DIR/not-git"
out=$(web_port_after_source "$WORK_DIR/not-git" 2>&1) && got=0 || got=$?
if [[ "$got" == 0 && "$out" == unset ]]; then
  echo "ok: gitリポジトリの外では何もしない"
else
  ng "gitリポジトリの外では何もしない (got $got)"
  echo "  output: $out"
fi

# 番号4〜98を埋める。割り当ての判定は ports.env の番号だけを見るため、時間のかかる割り当てを
# 繰り返さず、番号だけを書いた ports.env を置く
for ((i = 5; i <= 99; i++)); do
  add_worktree "wt$i"
  mkdir -p "$WORK_DIR/wt$i/.dev-env"
  echo "DEV_ENV_SLOT=$((i - 1))" > "$WORK_DIR/wt$i/.dev-env/ports.env"
done
add_worktree wt100
assert_ports "最大の番号は99" "$WORK_DIR/wt100" DEV_ENV_SLOT=99 WEB_PORT=29900
add_worktree wt102
out=$(run_ports "$WORK_DIR/wt102" 2>&1) && got=0 || got=$?
if [[ "$got" == 1 && "$out" == *"空いていません"* && ! -e "$WORK_DIR/wt102/.dev-env/ports.env" ]]; then
  echo "ok: 番号が99まで埋まっていればエラーで止める"
else
  ng "番号が99まで埋まっていればエラーで止める (expected exit 1, got $got)"
  echo "  output: $out"
fi

# mise は _.source のスクリプトが失敗しても既定値で続けるため、割り当てられなければ無効な値にする
out=$(web_port_after_source "$WORK_DIR/wt102" 2> /dev/null) && got=0 || got=$?
if [[ "$out" == unassigned ]]; then
  echo "ok: 番号を割り当てられなければ、ポートを無効な値にする"
else
  ng "番号を割り当てられなければ、ポートを無効な値にする (got $got, output: $out)"
fi

out=$(cd "$MAIN" && bash "$DEV_ENV" unknown 2>&1) && got=0 || got=$?
if [[ "$got" == 2 && "$out" == *Usage* ]]; then
  echo "ok: 不明なサブコマンドでは使い方を出して終了コード2"
else
  ng "不明なサブコマンドでは使い方を出して終了コード2 (got $got)"
  echo "  output: $out"
fi

in_script() {
  # $1: worktreeのディレクトリ, $2...: dev-env.sh を読み込んでから実行するコマンド
  local dir=$1
  shift
  # 動的な source は静的解析で辿れないため、別の bash で読み込む
  (cd "$dir" && bash -c 'source "$1" && shift && "$@"' bash "$DEV_ENV" "$@")
}

can_inspect_processes() {
  # Claude Code のサンドボックスなど、ps を使えない環境では、プロセスを確かめるテストを飛ばす
  ps -o pid= -p $$ > /dev/null 2>&1
}

# PIDファイルが残ったまま、そのPIDを別のプロセスが使っている場合（再起動の後など）
if can_inspect_processes; then
sleep 30 &
other_pid=$!
mkdir -p "$MAIN/.dev-env"
echo "$other_pid" > "$MAIN/.dev-env/backend.pid"
if ! in_script "$MAIN" pid_of backend > /dev/null && [[ ! -e "$MAIN/.dev-env/backend.pid" ]]; then
  echo "ok: 起動したときの記録と一致しないプロセスは起動中とみなさず、PIDファイルを消す"
else
  ng "起動したときの記録と一致しないプロセスは起動中とみなさず、PIDファイルを消す"
fi
in_script "$MAIN" record_pid backend "$other_pid"
if [[ "$(in_script "$MAIN" pid_of backend)" == "$other_pid" ]]; then
  echo "ok: 記録したプロセスは起動中とみなす"
else
  ng "記録したプロセスは起動中とみなす"
fi
kill "$other_pid"
wait "$other_pid" 2>/dev/null || true
if ! in_script "$MAIN" pid_of backend > /dev/null; then
  echo "ok: 終了したプロセスは起動中とみなさない"
else
  ng "終了したプロセスは起動中とみなさない"
fi
else
  echo "skip: ps を使えないため、PIDファイルのテストを飛ばす"
fi

# macOS の ps は lstart を列の幅まで空白で埋めて出力する。ps を使えない環境でも確かめられるよう、
# その出力を返す ps に差し替える
FAKE_BIN="$WORK_DIR/fake-bin"
mkdir -p "$FAKE_BIN"
printf '#!/bin/sh\nprintf "Sun Dec 20 21:50:44 2026    \\n"\n' > "$FAKE_BIN/ps"
chmod +x "$FAKE_BIN/ps"
rm -f "$MAIN/.dev-env/backend.pid"
PATH="$FAKE_BIN:$PATH" in_script "$MAIN" record_pid backend 12345
if [[ "$(PATH="$FAKE_BIN:$PATH" in_script "$MAIN" pid_of backend)" == 12345 ]]; then
  echo "ok: ps が開始時刻の後ろを空白で埋めても、記録したプロセスは起動中とみなす"
else
  ng "ps が開始時刻の後ろを空白で埋めても、記録したプロセスは起動中とみなす"
fi

# Claude Code のサンドボックスでは ps を実行できない。そのときに動いているサーバーの
# PIDファイルを消すと、down で止められなくなる
printf '#!/bin/sh\nexit 1\n' > "$FAKE_BIN/ps"
printf '12345\nSun Dec 20 21:50:44 2026\n' > "$MAIN/.dev-env/backend.pid"
if ! PATH="$FAKE_BIN:$PATH" in_script "$MAIN" pid_of backend > /dev/null && [[ -e "$MAIN/.dev-env/backend.pid" ]]; then
  echo "ok: ps を使えないときは、PIDファイルを消さない"
else
  ng "ps を使えないときは、PIDファイルを消さない"
fi
printf '12345\nSun Dec 20 21:50:44 2026\n' > "$MAIN/.dev-env/backend.pid"
PATH="$FAKE_BIN:$PATH" in_script "$MAIN" stop_server backend > /dev/null
if [[ -e "$MAIN/.dev-env/backend.pid" ]]; then
  echo "ok: ps を使えないときは、停止の処理でもPIDファイルを消さない"
else
  ng "ps を使えないときは、停止の処理でもPIDファイルを消さない"
fi
rm -f "$MAIN/.dev-env/backend.pid"

# mise.toml の既定値が dev-env.sh の番号0のポートと一致していないと、
# ports.env がないworktreeで別のポートを使ってしまう
main_ports=$(run_ports "$MAIN" | grep -v -e '^DEV_ENV_SLOT=' -e '^COMPOSE_PROJECT_NAME=')
mismatch=""
while IFS='=' read -r name value; do
  grep -qxF "$name = \"{{ env.$name | default(value='$value') }}\"" "$SCRIPT_DIR/../mise.toml" || mismatch="$mismatch $name"
done <<< "$main_ports"
if [[ -z "$mismatch" ]]; then
  echo "ok: mise.toml の既定値が番号0のポートと一致する"
else
  ng "mise.toml の既定値が番号0のポートと一致する (mismatch:$mismatch)"
fi

# 番号0〜99のすべてのポートを計算し、どの番号の他のポートとも重ならないか確かめる
all_ports=$(cd "$MAIN" && bash -s "$DEV_ENV" <<'EOF'
source "$1"
for ((slot = 0; slot <= MAX_SLOT; slot++)); do
  for entry in "${PORTS[@]}"; do
    read -r name default offset <<< "$entry"
    port_for_slot "$slot" "$default" "$offset"
  done
done
EOF
)
dup=$(sort <<< "$all_ports" | uniq -d)
if [[ -n "$all_ports" && -z "$dup" ]]; then
  echo "ok: すべての番号のポートが重ならない"
else
  ng "すべての番号のポートが重ならない (duplicated: $(tr '\n' ' ' <<< "$dup"))"
fi

if [[ "$failures" -gt 0 ]]; then
  echo "$failures test(s) failed"
  exit 1
fi
echo "all tests passed"
