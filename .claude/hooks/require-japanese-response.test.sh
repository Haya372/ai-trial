#!/bin/bash
# require-japanese-response.sh の判定を、一時的なトランスクリプトで検証する。
# Usage: bash .claude/hooks/require-japanese-response.test.sh
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
HOOK="$SCRIPT_DIR/require-japanese-response.sh"
WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/require-japanese-response-test.XXXXXX")
trap 'rm -rf "$WORK_DIR"' EXIT
TRANSCRIPT="$WORK_DIR/transcript.jsonl"

failures=0
ng() {
  echo "NG: $1"
  failures=$((failures + 1))
}

assistant_text() {
  # $1: 応答の本文
  jq -cn --arg t "$1" '{type:"assistant",message:{role:"assistant",content:[{type:"text",text:$t}]}}'
}

assistant_tool_use() {
  jq -cn '{type:"assistant",message:{role:"assistant",content:[{type:"tool_use",id:"t1",name:"Bash",input:{command:"ls"}}]}}'
}

run_hook() {
  # $1: stop_hook_active
  jq -cn --arg p "$TRANSCRIPT" --argjson active "$1" '{transcript_path:$p,stop_hook_active:$active}' | sh "$HOOK"
}

assert_allowed() {
  # $1: テスト名, $2: stop_hook_active（省略時 false）
  local name=$1 out
  out=$(run_hook "${2:-false}")
  if [[ -z "$out" ]]; then
    echo "ok: $name"
  else
    ng "$name (expected no output)"
    echo "  output: $out"
  fi
}

assert_blocked() {
  # $1: テスト名
  local name=$1 out
  out=$(run_hook false)
  if [[ "$(jq -r '.decision // empty' <<< "$out" 2>/dev/null)" == "block" ]]; then
    echo "ok: $name"
  else
    ng "$name (expected decision=block)"
    echo "  output: $out"
  fi
}

ENGLISH="I've worked Issue #411 through to opening PR #511, and posted 2 review comments on it."
JAPANESE="Issue #411 を対応して PR #511 を作成しました。"

assistant_text "$ENGLISH" > "$TRANSCRIPT"
assert_blocked "最後の応答が英語だけなら止める"

assistant_text "$JAPANESE" > "$TRANSCRIPT"
assert_allowed "最後の応答に日本語があれば止めない"

{ assistant_text "$ENGLISH"; assistant_text "$JAPANESE"; } > "$TRANSCRIPT"
assert_allowed "途中の応答が英語でも、最後の応答で判定する"

{ assistant_text "$ENGLISH"; assistant_tool_use; } > "$TRANSCRIPT"
assert_blocked "ツール呼び出しだけのメッセージを飛ばして、最後の本文で判定する"

assistant_text "$ENGLISH" > "$TRANSCRIPT"
assert_allowed "stop_hook_active が true なら止めない（無限ループ防止）" true

assistant_text "Done. https://github.com/Haya372/ai-trial/pull/511" > "$TRANSCRIPT"
assert_allowed "URLを除いた英字が短い応答は止めない"

FENCE='```'
assistant_text "$JAPANESE
${FENCE}go
func main() { fmt.Println(\"this is a long english code block\") }
${FENCE}" > "$TRANSCRIPT"
assert_allowed "コードブロックが英語でも本文に日本語があれば止めない"

: > "$TRANSCRIPT"
assert_allowed "応答がなければ止めない"

if [[ "$failures" -gt 0 ]]; then
  echo "$failures 件失敗"
  exit 1
fi
