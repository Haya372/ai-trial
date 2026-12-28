#!/bin/sh
# PreToolUse(Edit|Write|MultiEdit): 仕様書・Issue・PR・ADRへの参照をコメントに書き込む編集を拒否する。
# 対象ファイルと検出パターンは scripts/check-comment-references.sh に置き、lefthook・CIと共有する。

INPUT=$(cat)
FILE=$(printf '%s' "$INPUT" | jq -r '.tool_input.file_path // empty')
if [ -z "$FILE" ]; then
  exit 0
fi

# 検査スクリプトはリポジトリルートからの相対パスで対象を判定する
case "$FILE" in
  "$CLAUDE_PROJECT_DIR"/*) REL=${FILE#"$CLAUDE_PROJECT_DIR"/} ;;
  /*) exit 0 ;;
  *) REL=$FILE ;;
esac

# Write は content、Edit は new_string、MultiEdit は edits[].new_string に書き込む内容がある
printf '%s' "$INPUT" |
  jq -r '.tool_input | .content // .new_string // ([.edits[]?.new_string] | join("\n"))' |
  bash "$CLAUDE_PROJECT_DIR/scripts/check-comment-references.sh" --stdin "$REL" > /dev/null 2>&1
# 検査スクリプト自体のエラー（終了コード2以上）で編集を止めない。違反はlefthook・CIでも検出する
if [ $? -ne 1 ]; then
  exit 0
fi

jq -n '{hookSpecificOutput:{hookEventName:"PreToolUse",permissionDecision:"deny",permissionDecisionReason:"コードコメントに仕様書・Issue・PR・ADRへの参照（SPEC-012・#532・ADR-040など）は書けません。参照の代わりに、その仕様が求める理由そのものをコメントに書くか、コードから読み取れる内容ならコメントを書かないでください（docs/guidelines/guidelines.md の「コードコメント」）。参照はコミットメッセージ・PR本文に書きます。"}}'
