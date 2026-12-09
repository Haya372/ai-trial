#!/bin/bash
# check-doc-numbers.sh の判定と終了コードを一時ディレクトリで検証する。
# Usage: bash scripts/check-doc-numbers.test.sh
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
CHECK="$SCRIPT_DIR/check-doc-numbers.sh"
WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/check-doc-numbers-test.XXXXXX")
trap 'rm -rf "$WORK_DIR"' EXIT

failures=0
ng() {
  echo "NG: $1"
  failures=$((failures + 1))
}

setup() {
  # $@: 作成するファイル（docs/ からの相対パス）
  rm -rf "$WORK_DIR/docs"
  mkdir -p "$WORK_DIR/docs/adr" "$WORK_DIR/docs/spec" "$WORK_DIR/docs/prd"
  local f
  for f in "$@"; do
    touch "$WORK_DIR/docs/$f"
  done
}

assert_allowed() {
  # $1: テスト名
  local name=$1 out got=0
  out=$(bash "$CHECK" "$WORK_DIR" 2>&1) || got=$?
  if [[ "$got" == 0 ]]; then
    echo "ok: $name"
  else
    ng "$name (expected exit 0, got $got)"
    echo "  output: $out"
  fi
}

assert_rejected() {
  # $1: テスト名, $2...: 重複として出力されるべきファイル（docs/ からの相対パス）
  # 終了コードだけでは、検出とスクリプト自体のエラーを区別できないため、出力されたファイルも確かめる
  local name=$1 out got=0 f missing=""
  shift
  out=$(bash "$CHECK" "$WORK_DIR" 2>&1) || got=$?
  for f in "$@"; do
    grep -qxF "  docs/$f" <<< "$out" || missing="$missing docs/$f"
  done
  if [[ "$got" == 1 && -z "$missing" ]]; then
    echo "ok: $name"
  else
    ng "$name (expected exit 1 reporting$*, got $got, missing:${missing:- none})"
    echo "  output: $out"
  fi
}

setup adr/ADR-001-a.md adr/ADR-002-b.md spec/SPEC-001-a.md prd/PRD-001-a.md adr/template.md spec/template.md prd/template.md
assert_allowed "番号が重複していなければ終了コード0"

setup adr/ADR-013-a.md spec/SPEC-013-a.md prd/PRD-013-a.md
assert_allowed "種類が違えば同じ番号でも重複としない"

setup spec/SPEC-013-event-search.md spec/SPEC-013-account-management.md spec/SPEC-014-x.md
assert_rejected "同じSPEC番号のファイルを両方出力する" spec/SPEC-013-event-search.md spec/SPEC-013-account-management.md

setup adr/ADR-046-a.md adr/ADR-046-b.md
assert_rejected "ADRの番号重複を検出する" adr/ADR-046-a.md adr/ADR-046-b.md

setup prd/PRD-016-a.md prd/PRD-016-b.md
assert_rejected "PRDの番号重複を検出する" prd/PRD-016-a.md prd/PRD-016-b.md

setup spec/SPEC-001-a.md spec/SPEC-001-b.md adr/ADR-002-a.md adr/ADR-002-b.md
assert_rejected "複数の種類の重複をまとめて出力する" spec/SPEC-001-a.md spec/SPEC-001-b.md adr/ADR-002-a.md adr/ADR-002-b.md

if [[ "$failures" -gt 0 ]]; then
  echo "$failures 件失敗"
  exit 1
fi
