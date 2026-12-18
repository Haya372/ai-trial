#!/bin/bash
# apps/・packages/ の手書きコードに、Linterを抑制するコメント（//nolint・eslint-disable・
# oxlint-disable）がないか検査する（#661）。lefthook・CI・Claude Code の hook から呼び出し、
# 対象ファイルと検出パターンの定義はこのスクリプトだけに置く。
# 例外が必要なときは、抑制コメントではなく各Linterの設定ファイル（.golangci.yml の
# exclusions・.oxlintrc.jsonc の overrides）に理由を添えて書く。
#
# Usage:
#   bash scripts/check-lint-suppression.sh              git管理下の対象ファイルをすべて検査する
#   bash scripts/check-lint-suppression.sh <file>...    指定したファイルのうち対象のものを検査する
#   bash scripts/check-lint-suppression.sh --stdin <path>
#                                                       標準入力の内容を <path> のファイルとして検査する
# 終了コード: 0 違反なし / 1 違反あり / 2 使い方の誤り
set -euo pipefail

# golangci-lint は "//nolint" を、oxlint は eslint-disable と oxlint-disable の両方を解釈する。
# "// nolintlint" のようにLinter名として書いた文は、直後が英数字なので対象にしない。
PATTERN='//[[:space:]]*nolint([^[:alnum:]_]|$)|eslint-disable|oxlint-disable'

is_target() {
  # $1: リポジトリルートからの相対パス
  case "$1" in
    apps/* | packages/*) ;;
    *) return 1 ;;
  esac
  case "$1" in
    # 生成コード: TanStack Router・sqlc・orval・mockgen
    *.gen.ts | */generated/* | apps/web/src/api/* | */mock/* | *_mock.go) return 1 ;;
    */node_modules/* | */dist/*) return 1 ;;
  esac
  case "$1" in
    *.go | *.ts | *.tsx | *.mts | *.cts | *.js | *.jsx | *.mjs | *.cjs) return 0 ;;
  esac
  return 1
}

violations=()

check_content() {
  # $1: 表示するパス, $2: 読むファイル（省略時は標準入力）。違反を violations に加える
  local path=$1 source=${2:--} line
  while IFS= read -r line; do
    violations+=("  $path:$line")
  done < <(grep -nE "$PATTERN" "$source" || true)
}

report() {
  if (( ${#violations[@]} == 0 )); then
    exit 0
  fi
  echo "Lint suppression comments are not allowed (#661):" >&2
  printf '%s\n' "${violations[@]}" >&2
  echo "Fix the code, or add the exception with its reason to the linter config (.golangci.yml exclusions / .oxlintrc.jsonc overrides)." >&2
  exit 1
}

if [[ "${1:-}" == "--stdin" ]]; then
  if [[ -z "${2:-}" ]]; then
    echo "usage: $0 --stdin <path>" >&2
    exit 2
  fi
  if is_target "$2"; then
    check_content "$2"
  fi
  report
fi

cd "$(git rev-parse --show-toplevel)"

files=()
if (( $# > 0 )); then
  files=("$@")
else
  while IFS= read -r -d '' file; do
    files+=("$file")
  done < <(git ls-files -z -- apps packages)
fi

for file in "${files[@]}"; do
  # 削除をステージしたファイルは lefthook の staged_files に残るが、検査する内容がない
  [[ -f "$file" ]] || continue
  is_target "$file" || continue
  check_content "$file" "$file"
done

report
