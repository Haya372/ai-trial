#!/bin/bash
# apps/・packages/ の手書きコードに、Linterを抑制するコメント（//nolint・eslint-disable・
# oxlint-disable）がないか検査する（#661）。lefthook・CI・Claude Code の hook から呼び出し、
# 検出パターンの定義はこのスクリプトだけに置く。対象ファイルは scripts/lib/check-source-pattern.sh で決める。
# 例外が必要なときは、抑制コメントではなく各Linterの設定ファイル（.golangci.yml の
# exclusions・.oxlintrc.jsonc の overrides）に理由を添えて書く。
#
# Usage:
#   bash scripts/check-lint-suppression.sh              git管理下の対象ファイルをすべて検査する
#   bash scripts/check-lint-suppression.sh <file>...    指定したファイルのうち対象のものを検査する
#                                                       （ステージした内容を読む。インデックスにない場合は作業ツリー）
#   bash scripts/check-lint-suppression.sh --stdin <path>
#                                                       標準入力の内容を <path> のファイルとして検査する
# 終了コード: 0 違反なし / 1 違反あり / 2 使い方の誤り
set -euo pipefail

# shellcheck source=scripts/lib/check-source-pattern.sh
source "$(dirname "$0")/lib/check-source-pattern.sh"

# golangci-lint は "//nolint" を、oxlint は eslint-disable と oxlint-disable の両方を解釈する。
# "// nolintlint" のようにLinter名として書いた文は、直後が英数字なので対象にしない。
PATTERN='//[[:space:]]*nolint([^[:alnum:]_]|$)|eslint-disable|oxlint-disable'

run_source_pattern_check "$PATTERN" \
  "Lint suppression comments are not allowed (#661):" \
  "Fix the code, or add the exception with its reason to the linter config (.golangci.yml exclusions / .oxlintrc.jsonc overrides)." \
  "$@"
