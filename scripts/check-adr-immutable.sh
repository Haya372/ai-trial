#!/bin/bash
# 承認済み・廃止のADRの本文が変更されていないか検査する（write-adr スキルのステップ4）。
# 変更前のステータスが「承認済」「廃止」のADRについて、次のどれかに当たれば失敗する。
#   - 変更後の版にファイルがない（削除・名前変更）
#   - ステータス行を除いた内容が変わっている
#   - ステータスの変更が「承認済 → 廃止（…）」以外
# Usage: bash scripts/check-adr-immutable.sh [--base <ref>]
#   引数なし      ステージ済みの内容を、origin/main とのマージベースの版と比べる（lefthook の pre-commit）。
#                 origin/main がなければ HEAD の版と比べる
#   --base <ref>  HEAD の内容を、<ref> とのマージベースの版と比べる（CI）
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

STATUS_PREFIX='- ステータス: '

if [[ "${1:-}" == "--base" ]]; then
  # "-h" などをオプションとして解釈させず、存在するコミットだけを受け付ける
  base_ref=$(git rev-parse --verify --quiet --end-of-options "${2:?--base requires a ref}^{commit}") || {
    echo "--base: not a commit: $2" >&2
    exit 2
  }
  base=$(git merge-base "$base_ref" HEAD) || {
    echo "--base: no merge base with HEAD: $2" >&2
    exit 2
  }
  after_prefix="HEAD:"
else
  # ブランチでコミット済みの書き換えを元に戻す変更も通すため、ブランチの起点と比べる
  base=$(git merge-base origin/main HEAD 2>/dev/null || git rev-parse HEAD)
  after_prefix=":"
fi

status_line() {
  grep -m1 -- "^${STATUS_PREFIX}" <<< "$1" || true
}

without_status() {
  # status_line で選んだ最初の1行だけを除き、同じ書き出しの他の行は比較に残す
  awk -v p="$STATUS_PREFIX" '!done && index($0, p) == 1 { done = 1; next } { print }' <<< "$1"
}

# ls-tree の失敗を違反なしとして扱わないよう、パイプラインの外で実行する
adr_tree=$(git ls-tree -r --name-only "$base" -- docs/adr/)

violations=()
while IFS= read -r file; do
  before=$(git show "$base:$file")
  before_status=$(status_line "$before")
  case "$before_status" in
    "${STATUS_PREFIX}承認済" | "${STATUS_PREFIX}廃止"*) ;;
    *) continue ;;
  esac

  if ! after=$(git show "$after_prefix$file" 2>/dev/null); then
    violations+=("$file")
    continue
  fi
  [[ "$before" == "$after" ]] && continue

  after_status=$(status_line "$after")
  if [[ "$after_status" != "$before_status" ]]; then
    if [[ "$before_status" != "${STATUS_PREFIX}承認済" || "$after_status" != "${STATUS_PREFIX}廃止（"* ]]; then
      violations+=("$file")
      continue
    fi
  fi

  if [[ "$(without_status "$before")" != "$(without_status "$after")" ]]; then
    violations+=("$file")
  fi
done < <(grep -E '^docs/adr/ADR-[^/]*\.md$' <<< "$adr_tree" || true)

if (( ${#violations[@]} > 0 )); then
  echo "承認済み・廃止のADRが変更されています。変更できるのは「承認済 → 廃止（…）」のステータス行だけです。決定を変える場合は新しいADRで置き換えてください（write-adr スキルのステップ4）:" >&2
  printf '  %s\n' "${violations[@]}" >&2
  exit 1
fi
