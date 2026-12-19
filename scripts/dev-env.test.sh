#!/bin/bash
# dev-env.sh のポートの割り当てを、一時ディレクトリに作ったgitリポジトリとworktreeで検証する。
# サーバーの起動・停止（up/down）はDockerとポートの待ち受けが必要なため、ここでは検証しない。
# Usage: bash scripts/dev-env.test.sh
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
DEV_ENV="$SCRIPT_DIR/dev-env.sh"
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
  E2E_WEB_PORT=4173 E2E_BACKEND_PORT=8081 E2E_MOCK_IDP_PORT=9401 \
  DB_PORT=5432 REDIS_PORT=6379

add_worktree wt1
assert_ports "2つ目のworktreeには既定値に100を足したポートを割り当てる" "$WORK_DIR/wt1" \
  DEV_ENV_SLOT=1 WEB_PORT=5273 BACKEND_PORT=8180 MOCK_IDP_PORT=9500 \
  E2E_WEB_PORT=4273 E2E_BACKEND_PORT=8181 E2E_MOCK_IDP_PORT=9501 \
  DB_PORT=5532 REDIS_PORT=6479

if [[ -f "$WORK_DIR/wt1/.dev-env/ports.env" ]] && grep -qxF DEV_ENV_SLOT=1 "$WORK_DIR/wt1/.dev-env/ports.env"; then
  echo "ok: 割り当てたポートをworktreeの .dev-env/ports.env に保存する"
else
  ng "割り当てたポートをworktreeの .dev-env/ports.env に保存する"
fi

add_worktree wt2
assert_ports "使われていない番号のうち最小のものを割り当てる" "$WORK_DIR/wt2" DEV_ENV_SLOT=2 WEB_PORT=5373

assert_ports "割り当て済みのworktreeでは同じポートを返す" "$WORK_DIR/wt1" DEV_ENV_SLOT=1 WEB_PORT=5273

rm -rf "$WORK_DIR/wt1/.dev-env"
add_worktree wt3
assert_ports "空いた番号を再利用する" "$WORK_DIR/wt3" DEV_ENV_SLOT=1

rm -rf "$WORK_DIR/wt2"
add_worktree wt4
assert_ports "ディレクトリが削除されたworktreeがあっても割り当てられる" "$WORK_DIR/wt4" DEV_ENV_SLOT=2

for i in 5 6 7 8 9 10 11; do
  add_worktree "wt$i"
  run_ports "$WORK_DIR/wt$i" >/dev/null
done
add_worktree wt12
out=$(run_ports "$WORK_DIR/wt12" 2>&1) && got=0 || got=$?
if [[ "$got" == 1 && "$out" == *"空いていません"* && ! -e "$WORK_DIR/wt12/.dev-env/ports.env" ]]; then
  echo "ok: 番号が9まで埋まっていればエラーで止める"
else
  ng "番号が9まで埋まっていればエラーで止める (expected exit 1, got $got)"
  echo "  output: $out"
fi

out=$(cd "$MAIN" && bash "$DEV_ENV" unknown 2>&1) && got=0 || got=$?
if [[ "$got" == 2 && "$out" == *Usage* ]]; then
  echo "ok: 不明なサブコマンドでは使い方を出して終了コード2"
else
  ng "不明なサブコマンドでは使い方を出して終了コード2 (got $got)"
  echo "  output: $out"
fi

if [[ "$failures" -gt 0 ]]; then
  echo "$failures test(s) failed"
  exit 1
fi
echo "all tests passed"
