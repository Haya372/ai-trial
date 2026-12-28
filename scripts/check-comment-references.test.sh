#!/bin/bash
# check-comment-references.sh の検出対象と終了コードを一時リポジトリで検証する。
# 対象ファイルの判定・ステージした内容の読み取りは check-lint-suppression.test.sh で検証している。
# Usage: bash scripts/check-comment-references.test.sh
set -euo pipefail

# 開発者のグローバル設定（commit.gpgsign・core.hooksPath など）を一時リポジトリに持ち込まない
export GIT_CONFIG_GLOBAL=/dev/null
export GIT_CONFIG_NOSYSTEM=1

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
CHECK="$SCRIPT_DIR/check-comment-references.sh"
WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/check-comment-references-test.XXXXXX")
trap 'rm -rf "$WORK_DIR"' EXIT

failures=0
ng() {
  echo "NG: $1"
  failures=$((failures + 1))
}

assert_allowed() {
  # $1: テスト名, $2...: check-comment-references.sh の引数（標準入力はそのまま渡す）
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
  # $1: テスト名, $2: 違反として出力されるべき「ファイル:行」, $3...: check-comment-references.sh の引数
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
  mkdir -p "$WORK_DIR/repo/apps/backend" "$WORK_DIR/repo/apps/web/src"
  cd "$WORK_DIR/repo"
  git init -q -b main
  printf '%s\n' apps/web/src/routeTree.gen.ts > .gitignore
  printf 'package main\n\nfunc main() {}\n' > apps/backend/main.go
  git add .
}

add_file() {
  # $1: パス, $2: 内容。git管理下に加える
  mkdir -p "$(dirname "$1")"
  printf '%s\n' "$2" > "$1"
  git add "$1"
}

# --- 検出するもの ---

reset_repo
add_file apps/backend/x.go $'package main\n\n// The state must match the cookie (SPEC-012).\nvar a = 1'
assert_rejected "a spec ID in a Go line comment is rejected" apps/backend/x.go:3

reset_repo
add_file apps/backend/x.go $'package main\n\nvar a = 1 // see #532'
assert_rejected "an issue number in a trailing comment is rejected" apps/backend/x.go:3

reset_repo
add_file apps/web/src/a.ts $'/**\n * Kept in sync with the server (ADR-040).\n */\nexport const a = 1'
assert_rejected "an ADR ID in a JSDoc line is rejected" apps/web/src/a.ts:2

reset_repo
add_file apps/web/src/a.ts $'/* PRD-3 */\nexport const a = 1'
assert_rejected "a PRD ID in a block comment is rejected" apps/web/src/a.ts:1

reset_repo
add_file apps/web/src/a.tsx $'export const A = () => (\n  <div>{/* (#661) */}</div>\n)'
assert_rejected "an issue number in a JSX comment is rejected" apps/web/src/a.tsx:2

# --- 検出しないもの ---

reset_repo
add_file apps/backend/x.go $'package main\n\nvar name = "SPEC-012 #532"'
assert_allowed "references in string literals outside comments pass"

reset_repo
add_file apps/web/src/a.ts $'const url = "https://example.com/#12"\n// The anchor jumps to the 3rd section#2.\nexport const a = url'
assert_allowed "URL fragments and # glued to a word pass"

reset_repo
add_file apps/web/src/a.ts $'// The color is #fff on dark mode.\nexport const a = 1'
assert_allowed "a # followed by letters passes"

reset_repo
add_file scripts/x.sh '# See SPEC-012 and #532.'
add_file apps/web/README.md 'See SPEC-012 and #532.'
assert_allowed "files outside apps/packages code are not checked"

reset_repo
mkdir -p apps/web/src
printf '// SPEC-012\n' > apps/web/src/routeTree.gen.ts
assert_allowed "a given gitignored (generated) file is skipped" apps/web/src/routeTree.gen.ts

# --- 指定したファイル・標準入力 ---

reset_repo
printf 'package main\n\n// SPEC-014\n' > apps/backend/untracked.go
assert_rejected "a file given as an argument is checked" apps/backend/untracked.go:3 apps/backend/untracked.go

reset_repo
assert_rejected "--stdin checks the content as the given path" apps/backend/new.go:2 \
  --stdin apps/backend/new.go <<< $'package main\n// Purpose is returned even on failure (SPEC-014).'

reset_repo
assert_allowed "--stdin allows clean content" --stdin apps/backend/new.go <<< $'package main\n// The lock serializes concurrent callbacks.'

if (( failures > 0 )); then
  echo "$failures test(s) failed"
  exit 1
fi
echo "all tests passed"
