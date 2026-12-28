#!/bin/bash
# apps/・packages/ の手書きコードから、正規表現に一致する行を検出する処理。
# 検査スクリプトから source し、run_source_pattern_check を呼ぶ。
#
# run_source_pattern_check <pattern> <header> <hint> [args...]
#   <pattern>  grep -E の正規表現
#   <header>   違反があったときに一覧の前に出力する行
#   <hint>     違反があったときに一覧の後に出力する、直し方の説明
#   [args...]  呼び出し元スクリプトの引数をそのまま渡す
#     （なし）          git管理下の対象ファイルをすべて検査する
#     <file>...         指定したファイルのうち対象のものを検査する
#                       （ステージした内容を読む。インデックスにない場合は作業ツリー）
#     --stdin <path>    標準入力の内容を <path> のファイルとして検査する
# 終了コード: 0 違反なし / 1 違反あり / 2 使い方の誤り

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

run_source_pattern_check() {
  local pattern=$1 header=$2 hint=$3
  shift 3
  local violations=()

  check_content() {
    # $1: 表示するパス, $2: 読むファイル（省略時は標準入力）。違反を violations に加える
    local path=$1 source=${2:--} line
    while IFS= read -r line; do
      violations+=("  $path:$line")
    done < <(grep -nE "$pattern" "$source" || true)
  }

  report() {
    if (( ${#violations[@]} == 0 )); then
      exit 0
    fi
    echo "$header" >&2
    printf '%s\n' "${violations[@]}" >&2
    echo "$hint" >&2
    exit 1
  }

  cd "$(git rev-parse --show-toplevel)" || exit 2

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

  local files=() file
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
}
