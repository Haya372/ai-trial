#!/bin/bash
# check-adr-immutable.sh の判定と終了コードを一時リポジトリで検証する。
# Usage: bash scripts/check-adr-immutable.test.sh
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
CHECK="$SCRIPT_DIR/check-adr-immutable.sh"
WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/check-adr-immutable-test.XXXXXX")
trap 'rm -rf "$WORK_DIR"' EXIT

failures=0
assert_exit() {
  # $1: テスト名, $2: 期待する終了コード, $3...: 実行するコマンド
  local name=$1 want=$2 got=0
  shift 2
  "$@" > /dev/null 2>&1 || got=$?
  if [[ "$want" == "$got" ]]; then
    echo "ok: $name"
  else
    echo "NG: $name (expected exit $want, got $got)"
    failures=$((failures + 1))
  fi
}

reset_repo() {
  rm -rf "$WORK_DIR/repo"
  mkdir -p "$WORK_DIR/repo/docs/adr"
  cd "$WORK_DIR/repo"
  git init -q -b main
  git config user.email test@example.com
  git config user.name test
  printf '# ADR-001: a\n\n- ステータス: 承認済\n\n## 決定\n\n本文\n' > docs/adr/ADR-001-a.md
  printf '# ADR-002: b\n\n- ステータス: 提案中\n\n## 決定\n\n本文\n' > docs/adr/ADR-002-b.md
  git add . && git commit -q -m init
}

# 承認済みADRの本文の変更（ステージ済み）は失敗する
reset_repo
sed -i.bak 's/^本文$/書き換えた本文/' docs/adr/ADR-001-a.md && rm docs/adr/ADR-001-a.md.bak
git add docs/adr/ADR-001-a.md
assert_exit "approved ADR body change is rejected" 1 bash "$CHECK"

# 承認済みADRのステータス行だけの変更は通る
reset_repo
sed -i.bak 's/^- ステータス: 承認済$/- ステータス: 廃止（2026-11-29、[ADR-003](.\/ADR-003-c.md) により置き換え）/' docs/adr/ADR-001-a.md && rm docs/adr/ADR-001-a.md.bak
git add docs/adr/ADR-001-a.md
assert_exit "approved ADR status-only change is allowed" 0 bash "$CHECK"

# 提案中のADRの本文の変更は通る
reset_repo
sed -i.bak 's/^本文$/書き換えた本文/' docs/adr/ADR-002-b.md && rm docs/adr/ADR-002-b.md.bak
git add docs/adr/ADR-002-b.md
assert_exit "proposed ADR body change is allowed" 0 bash "$CHECK"

# 新規ADRの追加は通る
reset_repo
printf '# ADR-003: c\n\n- ステータス: 承認済\n\n本文\n' > docs/adr/ADR-003-c.md
git add docs/adr/ADR-003-c.md
assert_exit "new approved ADR is allowed" 0 bash "$CHECK"

# --base: ブランチのコミットで承認済みADRの本文を変えると失敗する
reset_repo
git switch -q -c feature
sed -i.bak 's/^本文$/書き換えた本文/' docs/adr/ADR-001-a.md && rm docs/adr/ADR-001-a.md.bak
git commit -q -am change
assert_exit "--base rejects committed approved ADR body change" 1 bash "$CHECK" --base main

# --base: 変更を打ち消すコミットを足し、ブランチ全体で差分がなければ通る
git revert --no-edit HEAD > /dev/null
assert_exit "--base allows a reverted change" 0 bash "$CHECK" --base main

if (( failures > 0 )); then
  echo "$failures test(s) failed"
  exit 1
fi
echo "all tests passed"
