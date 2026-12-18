#!/bin/bash
# check-lint-suppression.sh の検出対象と終了コードを一時リポジトリで検証する。
# Usage: bash scripts/check-lint-suppression.test.sh
set -euo pipefail

# 開発者のグローバル設定（commit.gpgsign・core.hooksPath など）を一時リポジトリに持ち込まない
export GIT_CONFIG_GLOBAL=/dev/null
export GIT_CONFIG_NOSYSTEM=1

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
CHECK="$SCRIPT_DIR/check-lint-suppression.sh"
WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/check-lint-suppression-test.XXXXXX")
trap 'rm -rf "$WORK_DIR"' EXIT

failures=0
ng() {
  echo "NG: $1"
  failures=$((failures + 1))
}

assert_allowed() {
  # $1: テスト名, $2...: check-lint-suppression.sh の引数（標準入力はそのまま渡す）
  local name=$1 out got=0
  shift
  out=$(bash "$CHECK" "$@" 2>&1) || got=$?
  if [[ "$got" == 0 ]]; then
    echo "ok: $name"
  else
    ng "$name (expected exit 0, got $got)"
    echo "  output: $out"
  fi
}

assert_rejected() {
  # $1: テスト名, $2: 違反として出力されるべき「ファイル:行」, $3...: check-lint-suppression.sh の引数
  # 終了コードだけでは、検出とスクリプト自体のエラーを区別できないため、出力された位置も確かめる
  local name=$1 location=$2 out got=0
  shift 2
  out=$(bash "$CHECK" "$@" 2>&1) || got=$?
  if [[ "$got" == 1 ]] && grep -q "^  $location:" <<< "$out"; then
    echo "ok: $name"
  else
    ng "$name (expected exit 1 reporting $location, got $got)"
    echo "  output: $out"
  fi
}

reset_repo() {
  rm -rf "$WORK_DIR/repo"
  mkdir -p "$WORK_DIR/repo/apps/backend" "$WORK_DIR/repo/apps/web/src" "$WORK_DIR/repo/packages/ui/src"
  cd "$WORK_DIR/repo"
  git init -q -b main
  # 生成コードはgitignoreで判定する
  printf '%s\n' apps/web/src/routeTree.gen.ts apps/backend/infrastructure/db/generated/ apps/web/src/api/ > .gitignore
  printf 'package main\n\nfunc main() {}\n' > apps/backend/main.go
  printf 'export const a = 1\n' > apps/web/src/a.ts
  git add .
}

add_file() {
  # $1: パス, $2: 内容。git管理下に加える
  mkdir -p "$(dirname "$1")"
  printf '%s\n' "$2" > "$1"
  git add "$1"
}

# --- git管理下のファイル全体（引数なし） ---

reset_repo
assert_allowed "a repository without suppression comments passes"

reset_repo
add_file apps/backend/x.go $'package main\n\nvar a = 1 //nolint:gosec // reason'
assert_rejected "//nolint in Go code is rejected" apps/backend/x.go:3

reset_repo
add_file apps/backend/x.go $'package main\n\n// nolint:errcheck\nvar a = 1'
assert_rejected "// nolint with a space is rejected" apps/backend/x.go:3

reset_repo
add_file apps/backend/x.go $'package main\n\n// nolintlint reports unused directives.\nvar a = 1'
assert_allowed "prose naming the nolintlint linter passes"

reset_repo
add_file apps/web/src/b.tsx $'// eslint-disable-next-line react-hooks/exhaustive-deps\nexport const b = 1'
assert_rejected "eslint-disable-next-line is rejected" apps/web/src/b.tsx:1

reset_repo
add_file packages/ui/src/c.ts $'/* eslint-disable */\nexport const c = 1'
assert_rejected "a file-wide eslint-disable in packages is rejected" packages/ui/src/c.ts:1

reset_repo
add_file apps/web/src/d.ts $'export const d = 1\n// oxlint-disable-next-line no-console'
assert_rejected "oxlint-disable-next-line is rejected" apps/web/src/d.ts:2

reset_repo
add_file apps/web/src/mock/handlers.ts $'// eslint-disable-next-line no-console\nexport const h = 1'
assert_rejected "hand-written code in a directory named mock is checked" apps/web/src/mock/handlers.ts:1

reset_repo
add_file scripts/x.sh '# eslint-disable'
add_file apps/web/README.md 'Do not write eslint-disable.'
assert_allowed "files outside apps/packages code are not checked"

reset_repo
printf '//nolint:gosec\n' > apps/backend/untracked.go
assert_allowed "untracked files are not checked without arguments"

# --- 指定したファイル（lefthook の staged_files） ---

reset_repo
printf 'package main\n\n//nolint:gosec\n' > apps/backend/untracked.go
assert_rejected "a file given as an argument is checked" apps/backend/untracked.go:3 apps/backend/untracked.go

reset_repo
add_file apps/backend/x.go '//nolint:gosec'
assert_allowed "only the given files are checked" apps/backend/main.go

reset_repo
assert_allowed "a given file that no longer exists is skipped" apps/backend/deleted.go

reset_repo
mkdir -p apps/backend/infrastructure/db/generated apps/web/src/api
printf '/* eslint-disable */\n' > apps/web/src/routeTree.gen.ts
printf '//nolint:all\n' > apps/backend/infrastructure/db/generated/q.go
printf '/* eslint-disable */\n' > apps/web/src/api/client.ts
assert_allowed "given gitignored (generated) files are skipped" \
  apps/web/src/routeTree.gen.ts apps/backend/infrastructure/db/generated/q.go apps/web/src/api/client.ts

reset_repo
add_file apps/backend/x.go $'package main\n\n//nolint:gosec'
printf 'package main\n' > apps/backend/x.go
assert_rejected "the staged content is checked, not the working tree" apps/backend/x.go:3 apps/backend/x.go

reset_repo
add_file apps/backend/x.go 'package main'
printf 'package main\n//nolint:gosec\n' > apps/backend/x.go
assert_allowed "an unstaged change in the working tree is not checked" apps/backend/x.go

# --- 標準入力の内容（Claude Code の hook） ---

reset_repo
assert_rejected "--stdin checks the content as the given path" apps/backend/new.go:2 \
  --stdin apps/backend/new.go <<< $'package main\nvar a = 1 //nolint:gosec // reason'

reset_repo
assert_allowed "--stdin allows clean content" --stdin apps/backend/new.go <<< 'package main'

reset_repo
assert_allowed "--stdin skips a gitignored (generated) path" --stdin apps/web/src/routeTree.gen.ts <<< '/* eslint-disable */'

reset_repo
assert_rejected "--stdin checks a path under a directory named mock" apps/web/src/mock/h.ts:1 \
  --stdin apps/web/src/mock/h.ts <<< '// eslint-disable-next-line no-console'

reset_repo
out=$(bash "$CHECK" --stdin 2>&1 < /dev/null) && got=0 || got=$?
if [[ "$got" != 0 && "$got" != 1 ]]; then
  echo "ok: --stdin without a path fails with a usage error"
else
  ng "--stdin without a path fails with a usage error (got $got)"
  echo "  output: $out"
fi

if (( failures > 0 )); then
  echo "$failures test(s) failed"
  exit 1
fi
echo "all tests passed"
