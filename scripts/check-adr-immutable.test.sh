#!/bin/bash
# check-adr-immutable.sh の判定と終了コードを一時リポジトリで検証する。
# Usage: bash scripts/check-adr-immutable.test.sh
set -euo pipefail

# 開発者のグローバル設定（commit.gpgsign・core.hooksPath など）を一時リポジトリに持ち込まない
export GIT_CONFIG_GLOBAL=/dev/null
export GIT_CONFIG_NOSYSTEM=1

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
CHECK="$SCRIPT_DIR/check-adr-immutable.sh"
WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/check-adr-immutable-test.XXXXXX")
trap 'rm -rf "$WORK_DIR"' EXIT

failures=0
ng() {
  echo "NG: $1"
  failures=$((failures + 1))
}

assert_allowed() {
  # $1: テスト名, $2...: check-adr-immutable.sh の引数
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
  # $1: テスト名, $2: 違反として出力されるべきファイル, $3...: check-adr-immutable.sh の引数
  # 終了コードだけでは、検出とスクリプト自体のエラーを区別できないため、出力されたファイルも確かめる
  local name=$1 file=$2 out got=0
  shift 2
  out=$(bash "$CHECK" "$@" 2>&1) || got=$?
  if [[ "$got" == 1 ]] && grep -qxF "  $file" <<< "$out"; then
    echo "ok: $name"
  else
    ng "$name (expected exit 1 reporting $file, got $got)"
    echo "  output: $out"
  fi
}

replace_line() {
  # $1: ファイル, $2: 置き換える行, $3: 置き換え後の行（空なら行を削除）
  local tmp
  tmp=$(mktemp "$WORK_DIR/replace.XXXXXX")
  # 置き換える行がないと、検査対象の変更がないままテストが進み、失敗の原因が分からなくなる
  if ! awk -v old="$2" -v new="$3" '$0 == old { found = 1; if (new != "") print new; next } { print } END { exit !found }' "$1" > "$tmp"; then
    echo "replace_line: '$2' not found in $1" >&2
    exit 2
  fi
  mv -f "$tmp" "$1"
}

assert_error() {
  # $1: テスト名, $2...: check-adr-immutable.sh の引数
  # 検査を実行できない引数は、違反なし（exit 0）として扱わず、エラーで終わること
  local name=$1 out got=0
  shift
  out=$(bash "$CHECK" "$@" 2>&1) || got=$?
  if [[ "$got" != 0 ]] && ! grep -q '^  docs/adr/' <<< "$out"; then
    echo "ok: $name"
  else
    ng "$name (expected an error, got exit $got)"
    echo "  output: $out"
  fi
}

APPROVED=docs/adr/ADR-001-a.md
PROPOSED=docs/adr/ADR-002-b.md
DEPRECATED=docs/adr/ADR-003-c.md
DEPRECATED_STATUS='- ステータス: 廃止（2026-11-01、[ADR-004](./ADR-004-d.md) により置き換え）'

reset_repo() {
  rm -rf "$WORK_DIR/repo"
  mkdir -p "$WORK_DIR/repo/docs/adr"
  cd "$WORK_DIR/repo"
  git init -q -b main
  git config user.email test@example.com
  git config user.name test
  printf '# ADR-001: a\n\n- ステータス: 承認済\n\n## 決定\n\n本文\n' > "$APPROVED"
  printf '# ADR-002: b\n\n- ステータス: 提案中\n\n## 決定\n\n本文\n' > "$PROPOSED"
  printf '# ADR-003: c\n\n%s\n\n## 決定\n\n本文\n' "$DEPRECATED_STATUS" > "$DEPRECATED"
  git add . && git commit -q -m init
}

# --- ステージ済みの変更（引数なし） ---

reset_repo
replace_line "$APPROVED" '本文' '書き換えた本文'
git add "$APPROVED"
assert_rejected "approved ADR body change is rejected" "$APPROVED"

reset_repo
replace_line "$APPROVED" '- ステータス: 承認済' '- ステータス: 廃止（2026-11-29、[ADR-005](./ADR-005-e.md) により置き換え）'
git add "$APPROVED"
assert_allowed "approved ADR status change to deprecated is allowed"

reset_repo
replace_line "$APPROVED" '- ステータス: 承認済' '- ステータス: 提案中'
git add "$APPROVED"
assert_rejected "approved ADR status change to proposed is rejected" "$APPROVED"

reset_repo
replace_line "$APPROVED" '- ステータス: 承認済' ''
git add "$APPROVED"
assert_rejected "removing the status line of an approved ADR is rejected" "$APPROVED"

reset_repo
printf '%s\n' '- ステータス: 撤回' >> "$APPROVED"
git add "$APPROVED"
assert_rejected "adding another status-like line to an approved ADR is rejected" "$APPROVED"

reset_repo
git mv "$APPROVED" docs/adr/ADR-001-renamed.md
replace_line docs/adr/ADR-001-renamed.md '本文' '書き換えた本文'
git add docs/adr/ADR-001-renamed.md
assert_rejected "renaming an approved ADR is rejected" "$APPROVED"

reset_repo
git rm -q "$APPROVED"
assert_rejected "deleting an approved ADR is rejected" "$APPROVED"

reset_repo
replace_line "$DEPRECATED" '本文' '書き換えた本文'
git add "$DEPRECATED"
assert_rejected "deprecated ADR body change is rejected" "$DEPRECATED"

reset_repo
replace_line "$DEPRECATED" "$DEPRECATED_STATUS" '- ステータス: 承認済'
git add "$DEPRECATED"
assert_rejected "deprecated ADR status change is rejected" "$DEPRECATED"

reset_repo
replace_line "$PROPOSED" '本文' '書き換えた本文'
git add "$PROPOSED"
assert_allowed "proposed ADR body change is allowed"

reset_repo
printf '# ADR-004: d\n\n- ステータス: 承認済\n\n本文\n' > docs/adr/ADR-004-d.md
git add docs/adr/ADR-004-d.md
assert_allowed "new approved ADR is allowed"

# 書き換えがコミット済みでも、origin/main の版に戻すコミットは通る
reset_repo
git update-ref refs/remotes/origin/main main
git switch -q -c feature
replace_line "$APPROVED" '本文' '書き換えた本文'
git commit -q -am change
git checkout origin/main -- "$APPROVED"
assert_allowed "restoring a committed approved ADR change is allowed"

# origin/main があるとき、コミット済みの書き換えが残っていれば拒否する
reset_repo
git update-ref refs/remotes/origin/main main
git switch -q -c feature
replace_line "$APPROVED" '本文' '書き換えた本文'
git commit -q -am change
replace_line "$PROPOSED" '本文' '書き換えた本文'
git add "$PROPOSED"
assert_rejected "a committed approved ADR change is rejected on the next commit" "$APPROVED"

# --- ブランチ全体（--base） ---

reset_repo
git switch -q -c feature
replace_line "$APPROVED" '本文' '書き換えた本文'
git commit -q -am change
assert_rejected "--base rejects committed approved ADR body change" "$APPROVED" --base main

# 変更を打ち消すコミットを足し、ブランチ全体で差分がなければ通る
git revert --no-edit HEAD > /dev/null
assert_allowed "--base allows a reverted change" --base main

# ステータスを提案中に変えた後でも、ベースの版が承認済みなら本文の変更を拒否する
reset_repo
git switch -q -c feature
replace_line "$APPROVED" '- ステータス: 承認済' '- ステータス: 提案中'
git commit -q -am status
replace_line "$APPROVED" '本文' '書き換えた本文'
git commit -q -am body
assert_rejected "--base rejects a body change after a status downgrade" "$APPROVED" --base main

# オプションとして解釈される値・存在しない参照は、検査を飛ばさずエラーにする
reset_repo
assert_error "--base with an option-like value fails" --base -h
assert_error "--base with an unknown ref fails" --base no-such-ref

# 履歴がつながらない ref は、違反（exit 1）と区別できるエラーにする
reset_repo
git switch -q --orphan unrelated
printf 'x\n' > other.md
git add other.md && git commit -q -m unrelated
git switch -q main
out=$(bash "$CHECK" --base unrelated 2>&1) && got=0 || got=$?
if [[ "$got" == 2 ]] && grep -q 'no merge base' <<< "$out"; then
  echo "ok: --base with unrelated history fails with exit 2"
else
  ng "--base with unrelated history fails with exit 2 (got $got)"
  echo "  output: $out"
fi

if (( failures > 0 )); then
  echo "$failures test(s) failed"
  exit 1
fi
echo "all tests passed"
