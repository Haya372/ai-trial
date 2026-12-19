#!/bin/sh
# PreToolUse(Edit|Write|MultiEdit): Linterを抑制するコメントを書き込む編集を拒否する（#661）。
# 対象ファイルと検出パターンは scripts/check-lint-suppression.sh に置き、lefthook・CIと共有する。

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
  bash "$CLAUDE_PROJECT_DIR/scripts/check-lint-suppression.sh" --stdin "$REL" > /dev/null 2>&1
# 検査スクリプト自体のエラー（終了コード2以上）で編集を止めない。違反はlefthook・CIでも検出する
if [ $? -ne 1 ]; then
  exit 0
fi

jq -n '{hookSpecificOutput:{hookEventName:"PreToolUse",permissionDecision:"deny",permissionDecisionReason:"Linterを抑制するコメント（//nolint・eslint-disable・oxlint-disable）は書けません（#661）。コードを直して違反を解消してください。ルールがプロジェクトに合わない・特定のパスだけ例外にすべき場合は、抑制コメントではなく apps/backend/.golangci.yml の exclusions や apps/web/.oxlintrc.jsonc の overrides に、path・ルールIDで対象を絞り理由を添えて追加する案をユーザーに相談してください。"}}'
