#!/bin/bash
# ADR・仕様書・PRDの番号（ADR-NNN・SPEC-NNN・PRD-NNN）が重複していないか検査する。
# 並行するPRが同じ番号を使うと、マージ後に重複する。PRのCIはベースブランチとのマージ結果で実行するため、
# CIの実行時点でマージ済みのPRとの衝突を検出できる。それより後に衝突したPRは、mainへのpush時に検出する。
# Usage: bash scripts/check-doc-numbers.sh [リポジトリのルート（省略時はカレントディレクトリ）]
set -euo pipefail

ROOT=${1:-.}
status=0

for kind in adr:ADR spec:SPEC prd:PRD; do
  dir=${kind%%:*}
  prefix=${kind##*:}
  dups=$(find "$ROOT/docs/$dir" -maxdepth 1 -name "$prefix-[0-9]*.md" -exec basename {} \; |
    sed -E "s/^($prefix-[0-9]+)-.*/\1/" | sort | uniq -d)
  for num in $dups; do
    if [[ "$status" == 0 ]]; then
      echo "番号が重複しています。後から追加した側を、origin/main とオープン中のPRで未使用の番号に変えてください。"
    fi
    status=1
    echo "$num:"
    find "$ROOT/docs/$dir" -maxdepth 1 -name "$num-*.md" -exec basename {} \; | sort | sed "s|^|  docs/$dir/|"
  done
done

exit "$status"
