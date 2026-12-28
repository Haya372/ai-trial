#!/bin/bash
# apps/・packages/ の手書きコードのコメントに、仕様書・Issue・PR・ADRへの参照（SPEC-012・#532・
# ADR-040・PRD-3 など）がないか検査する。lefthook・CI・Claude Code の hook から呼び出し、
# 検出パターンの定義はこのスクリプトだけに置く。対象ファイルは scripts/lib/check-source-pattern.sh で決める。
# 参照の代わりに、その仕様が求める理由そのものをコメントに書く（docs/guidelines/guidelines.md の「コードコメント」）。
#
# Usage:
#   bash scripts/check-comment-references.sh              git管理下の対象ファイルをすべて検査する
#   bash scripts/check-comment-references.sh <file>...    指定したファイルのうち対象のものを検査する
#   bash scripts/check-comment-references.sh --stdin <path>
#                                                         標準入力の内容を <path> のファイルとして検査する
# 終了コード: 0 違反なし / 1 違反あり / 2 使い方の誤り
set -euo pipefail

# shellcheck source=scripts/lib/check-source-pattern.sh
source "$(dirname "$0")/lib/check-source-pattern.sh"

# コメントの開始（//・/*・JSDocの継続行の *）より後ろにある参照だけを検出する。
# 文字列リテラル内のURLのフラグメント（https://example.com/#12）や、単語に続く #（section#2）は
# 参照ではないので、# の直前が英数字・/・#・& のものは対象にしない。
COMMENT_START='(//|/\*|^[[:space:]]*\*)'
REFERENCE='((SPEC|ADR|PRD)-[0-9]+|(^|[^[:alnum:]_/#&])#[0-9]+([^[:alnum:]_]|$))'

run_source_pattern_check "${COMMENT_START}.*${REFERENCE}" \
  "Comments must not reference specs, issues, PRs or ADRs:" \
  "Write the reason the spec gives instead of its ID (docs/guidelines/guidelines.md, Code comments). Keep the IDs in the commit message or PR." \
  "$@"
