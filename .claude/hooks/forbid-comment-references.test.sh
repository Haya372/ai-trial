#!/bin/bash
# forbid-comment-references.sh が、仕様書・Issueへの参照をコメントに書き込む編集だけを拒否することを検証する。
# Usage: bash .claude/hooks/forbid-comment-references.test.sh
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
HOOK="$SCRIPT_DIR/forbid-comment-references.sh"
CLAUDE_PROJECT_DIR=$(cd "$SCRIPT_DIR/../.." && pwd)
export CLAUDE_PROJECT_DIR

failures=0
ng() {
  echo "NG: $1"
  failures=$((failures + 1))
}

assert_allowed() {
  # $1: テスト名, $2: PreToolUse の入力（JSON）
  local out
  out=$(sh "$HOOK" <<< "$2")
  if [[ -z "$out" ]]; then
    echo "ok: $1"
  else
    ng "$1 (expected no output)"
    echo "  output: $out"
  fi
}

assert_denied() {
  # $1: テスト名, $2: PreToolUse の入力（JSON）
  local out
  out=$(sh "$HOOK" <<< "$2")
  if [[ "$(jq -r '.hookSpecificOutput.permissionDecision // empty' <<< "$out" 2>/dev/null)" == "deny" ]]; then
    echo "ok: $1"
  else
    ng "$1 (expected deny)"
    echo "  output: $out"
  fi
}

edit_input() {
  # $1: ファイルパス, $2: new_string
  jq -cn --arg f "$1" --arg s "$2" '{tool_name:"Edit",tool_input:{file_path:$f,old_string:"x",new_string:$s}}'
}

write_input() {
  # $1: ファイルパス, $2: content
  jq -cn --arg f "$1" --arg s "$2" '{tool_name:"Write",tool_input:{file_path:$f,content:$s}}'
}

GO_FILE="$CLAUDE_PROJECT_DIR/apps/backend/domain/x.go"
TS_FILE="$CLAUDE_PROJECT_DIR/apps/web/src/x.tsx"

assert_denied "Edit adding a spec ID to a Go comment is denied" \
  "$(edit_input "$GO_FILE" '// The state must match the cookie (SPEC-012).')"
assert_denied "Write with an issue number in a TSX comment is denied" \
  "$(write_input "$TS_FILE" $'// Workaround for #532\nexport const a = 1')"
assert_denied "MultiEdit with an ADR ID in one edit is denied" \
  "$(jq -cn --arg f "$TS_FILE" '{tool_name:"MultiEdit",tool_input:{file_path:$f,edits:[{old_string:"a",new_string:"b"},{old_string:"c",new_string:"// See ADR-040."}]}}')"
assert_denied "a path relative to the project is checked" \
  "$(edit_input apps/backend/domain/x.go '// SPEC-014')"

assert_allowed "Edit with a reason-only comment is allowed" \
  "$(edit_input "$GO_FILE" '// The lock serializes concurrent callbacks.')"
assert_allowed "files outside apps/packages are not checked" \
  "$(write_input "$CLAUDE_PROJECT_DIR/docs/guidelines/x.md" 'See SPEC-012 and #532.')"
assert_allowed "files outside the project are not checked" \
  "$(write_input /tmp/elsewhere/apps/backend/x.go '// SPEC-012')"
assert_allowed "input without a file path is allowed" \
  '{"tool_name":"Edit","tool_input":{}}'

if (( failures > 0 )); then
  echo "$failures test(s) failed"
  exit 1
fi
echo "all tests passed"
