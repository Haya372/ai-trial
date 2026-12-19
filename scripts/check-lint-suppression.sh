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
#                                                       （ステージした内容を読む。インデックスにない場合は作業ツリー）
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
    *.go | *.ts | *.tsx | *.mts | *.cts | *.js | *.jsx | *.mjs | *.cjs) ;;
    *) return 1 ;;
  esac
  # 生成コード（oapi-codegen・mockgen・sqlc・orval・TanStack Router）とビルド成果物は
  # gitignore対象なので、パスを列挙せずgitignoreで判定する
  ! git check-ignore -q --no-index -- "$1"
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

cd "$(git rev-parse --show-toplevel)"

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

files=()
if (( $# > 0 )); then
  files=("$@")
else
  while IFS= read -r -d '' file; do
    files+=("$file")
  done < <(git ls-files -z -- apps packages)
fi

for file in "${files[@]}"; do
  is_target "$file" || continue
  # コミットされるのはステージした内容なので、インデックスから読む
  if git cat-file -e ":$file" 2> /dev/null; then
    check_content "$file" < <(git show ":$file")
  elif [[ -f "$file" ]]; then
    check_content "$file" "$file"
  fi
  # どちらにもないファイル（削除をステージしたもの）は、検査する内容がない
done

report
