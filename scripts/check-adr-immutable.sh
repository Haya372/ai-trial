#!/bin/bash
# 承認済みADRの本文が変更されていないか検査する（write-adr スキルのステップ4）。
# 変更前のステータスが「承認済」のADRで、ステータス行以外の行が変わっていれば失敗する。
# Usage: bash scripts/check-adr-immutable.sh [--base <ref>]
#   引数なし      ステージ済みの変更を検査する（lefthook の pre-commit）
#   --base <ref>  <ref> とのマージベースから HEAD までの変更を検査する（CI）
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

if [[ "${1:-}" == "--base" ]]; then
  base=$(git merge-base "${2:?--base requires a ref}" HEAD)
  diff_args=("$base" HEAD)
else
  base=HEAD
  diff_args=(--cached)
fi

violations=()
while IFS= read -r file; do
  # 新規追加のADRは変更前の版がない
  before=$(git show "$base:$file" 2>/dev/null) || continue
  grep -qx -- '- ステータス: 承認済' <<< "$before" || continue

  changed=$(git diff -U0 "${diff_args[@]}" -- "$file" \
    | grep -E '^[-+]' \
    | grep -vE '^(\+\+\+|---) ' \
    | grep -vE '^[-+]- ステータス: ' || true)
  if [[ -n "$changed" ]]; then
    violations+=("$file")
  fi
done < <(git diff --name-only --diff-filter=M "${diff_args[@]}" -- 'docs/adr/ADR-*.md')

if (( ${#violations[@]} > 0 )); then
  echo "承認済みADRの本文が変更されています。ステータス行以外は変更せず、新しいADRで置き換えてください（write-adr スキルのステップ4）:" >&2
  printf '  %s\n' "${violations[@]}" >&2
  exit 1
fi
