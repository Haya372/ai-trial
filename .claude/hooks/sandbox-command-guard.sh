#!/bin/sh
# PreToolUse(Bash): sandbox環境で失敗しやすいコマンドの書き方をブロックし、代替手段に誘導する。

INPUT=$(cat)
CMD=$(printf '%s' "$INPUT" | jq -r '.tool_input.command // empty')
# 相対パスの解決に使う、Bashツールの作業ディレクトリ
HOOK_CWD=$(printf '%s' "$INPUT" | jq -r '.cwd // empty')
export HOOK_CWD

deny() {
  jq -n --arg reason "$1" '{hookSpecificOutput:{hookEventName:"PreToolUse",permissionDecision:"deny",permissionDecisionReason:$reason}}'
  exit 0
}

# 1. heredoc×コマンド置換（例: git commit -m "$(cat <<EOF ... EOF)"）
# heredocは改行なしでは書けないため、1行のgrep/rg/ag検索はパターン文字列を含んでいても通す。
# 2行目以降や && で連結された後続コマンドを除外対象にしないよう、単一行のコマンドに限定する。
if ! { [ "$(printf '%s' "$CMD" | wc -l)" -eq 0 ] && printf '%s' "$CMD" | grep -qE '^[[:space:]]*(grep|rg|ag)[[:space:]]'; } &&
  printf '%s' "$CMD" | grep -qE '\$\(\s*cat\s*<<'; then
  # shellcheck disable=SC2016 # 例示のため $(...) を展開せずに表示する
  deny 'heredocとcommand substitutionの組み合わせ（例: git commit -m "$(cat <<EOF ... EOF)" / gh pr create --body "$(cat <<EOF ...)"）はsandbox環境によって不安定になることがあります。一時ファイルを書いて、git commit -F <file>（$TMPDIR 配下）や gh pr create --body-file <file> / gh pr comment --body-file <file>（スクラッチパッド配下）を使ってください。'
fi

# 2. excludedCommandsの対象コマンドを他のコマンドと連結する
# sandbox.excludedCommands はコマンド単独で実行したときだけ効き、パイプや && で連結すると
# コマンド全体がsandbox内で実行される。ネットワークを使うgit操作とghは認証・TLSで失敗するため単独実行させる。
# 引用符内の | や ; 、2>&1・&> 等のリダイレクトは連結とみなさない。
# 引用符は左から1パスで除去する（"it's" のように別種の引用符を含む文字列で除去範囲がずれないように）。
# git/gh はコマンド位置（先頭・区切り文字の直後、環境変数代入の後）にあるときだけ対象とし、
# grep gh のような引数としての出現は対象外とする。
if printf '%s' "$CMD" | perl -0ne '
  s/'\''[^'\'']*'\''|"(?:\\.|[^"\\])*"//g;
  s/[0-9]*[<>]&[0-9-]+|&>>?//g;
  my $target = qr/(?:^|[|;&(\n])\s*(?:\w+=\S*\s+)*(?:git\s+(?:push|fetch|pull|ls-remote)|gh)(?:\s|$)/;
  exit((/$target/ && /[|;&\n]/) ? 0 : 1);
'; then
  deny 'git push/fetch/pull/ls-remote と gh は sandbox.excludedCommands の対象ですが、パイプ・&&・;・改行で他のコマンドと連結するとコマンド全体がsandbox内で実行され、認証やTLSで失敗します。他のコマンドと連結せず単独で実行してください（ghの出力整形は --jq を使ってください）。'
fi

# 3. scripts/dev-env.sh を他のコマンドと連結する
# 2と同じく、連結するとsandbox内で実行され、ポートの待ち受け・Dockerへの接続・ps が使えずに失敗する。
# sandbox内で status・down を実行すると、動いているサーバーを止まっていると誤って判断することもある。
if printf '%s' "$CMD" | perl -0ne '
  s/'\''[^'\'']*'\''|"(?:\\.|[^"\\])*"//g;
  s/[0-9]*[<>]&[0-9-]+|&>>?//g;
  my $target = qr/(?:^|[|;&(\n])\s*(?:\w+=\S*\s+)*bash\s+scripts\/dev-env\.sh(?:\s|$)/;
  exit((/$target/ && /[|;&\n]/) ? 0 : 1);
'; then
  deny 'bash scripts/dev-env.sh は sandbox.excludedCommands の対象ですが、パイプ・&&・;・改行で他のコマンドと連結するとコマンド全体がsandbox内で実行され、ポートの待ち受け・Dockerへの接続・ps が使えずに失敗します。他のコマンドと連結せず単独で実行してください（docs/guidelines/playwright-mcp-guide.md を参照）。'
fi

# 4. gh に sandbox の制限を迂回するファイルを読み書きさせる（判定は sandbox-command-guard-gh.pl）
GH_FILE_REASON=$(printf '%s' "$CMD" | perl "$(dirname "$0")/sandbox-command-guard-gh.pl")
if [ -n "$GH_FILE_REASON" ]; then
  deny "gh は sandbox.excludedCommands の対象で sandbox の外で動くため、sandbox の制限を迂回する書き方を拒否しました（対象: ${GH_FILE_REASON}）。gh に渡すファイルはプロジェクト配下（.env・secrets を除く）かスクラッチパッドに置き、展開・置換・リダイレクトを使わずに絶対パスか相対パスで渡してください。"
fi
