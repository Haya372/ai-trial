#!/bin/bash
# sandbox-command-guard.sh が、sandbox.excludedCommands の対象のコマンドを他のコマンドと
# 連結したときだけ拒否することを検証する。
# Usage: bash .claude/hooks/sandbox-command-guard.test.sh
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
HOOK="$SCRIPT_DIR/sandbox-command-guard.sh"

failures=0
ng() {
  echo "NG: $1"
  failures=$((failures + 1))
}

is_denied() {
  # $1: Bashツールに渡すコマンド
  jq -n --arg cmd "$1" '{tool_input:{command:$cmd}}' | sh "$HOOK" | grep -q '"permissionDecision": *"deny"'
}

assert_denied() {
  if is_denied "$1"; then echo "ok: 拒否する: $1"; else ng "拒否する: $1"; fi
}

assert_allowed() {
  if is_denied "$1"; then ng "許可する: $1"; else echo "ok: 許可する: $1"; fi
}

assert_denied 'git push && git status'
assert_allowed 'git push'
assert_denied 'gh stack submit && git status'
assert_allowed 'gh stack submit'
# gh stack 以外の gh は sandbox 内で動くため、連結してもよい
assert_allowed 'gh pr view 1 --json title | head -5'
assert_allowed 'gh pr list && gh issue list'
assert_denied 'bash scripts/dev-env.sh up 2>&1 | tail -5'
assert_denied 'bash scripts/dev-env.sh up && bash scripts/dev-env.sh status'
assert_allowed 'bash scripts/dev-env.sh up'
assert_allowed 'bash scripts/dev-env.sh status 2>&1'
assert_allowed 'grep -n "dev-env.sh" README.md | head'

if [[ "$failures" -gt 0 ]]; then
  echo "$failures test(s) failed"
  exit 1
fi
echo "all tests passed"
