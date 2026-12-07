#!/bin/sh
# Stop: 最後の応答が日本語を含まない英語の文章なら、日本語で書き直させる。
# settings.json の language を設定していても、長い作業やサブエージェントの英語の報告の後に
# 応答が英語になることがあるため、終了時に検査する。

INPUT=$(cat)

# 書き直しの応答で再び止めない（無限ループ防止）
[ "$(printf '%s' "$INPUT" | jq -r '.stop_hook_active // false')" = "true" ] && exit 0

TRANSCRIPT=$(printf '%s' "$INPUT" | jq -r '.transcript_path // empty')
[ -n "$TRANSCRIPT" ] && [ -f "$TRANSCRIPT" ] || exit 0

# 最後の本文（ツール呼び出しだけのメッセージは飛ばす）
TEXT=$(tail -n 300 "$TRANSCRIPT" | jq -Rrs '
  [split("\n")[] | fromjson? | select(.type == "assistant" and (.isSidechain | not))
   | [.message.content[]? | select(.type == "text") | .text] | join("\n") | select(length > 0)]
  | last // ""')

# コードブロック・インラインコード・URLを除いた本文に日本語がなく、英字が40字以上あれば英語の文章とみなす
if printf '%s' "$TEXT" | perl -CSD -0777 -ne '
  s/```.*?```//gs; s/`[^`]*`//g; s{https?://\S+}{}g;
  exit((!/[\p{Han}\p{Hiragana}\p{Katakana}]/ && (() = /[A-Za-z]/g) >= 40) ? 0 : 1);
'; then
  jq -n '{decision:"block",reason:"最後の応答が英語になっています。同じ内容を日本語で書き直してください（.claude/settings.json の language: japanese）。"}'
fi
exit 0
