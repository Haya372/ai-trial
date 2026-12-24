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
  deny 'heredocとcommand substitutionの組み合わせ（例: git commit -m "$(cat <<EOF ... EOF)" / gh pr create --body "$(cat <<EOF ...)"）はsandbox環境によって不安定になることがあります。$TMPDIR 配下に一時ファイルを書いて、git commit -F <file> や gh pr create --body-file <file> / gh pr comment --body-file <file> を使ってください。'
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

# 4. gh にsandboxの外のファイルを読ませる
# gh は sandbox.excludedCommands の対象でsandboxの外で動くため、sandboxが読み取りを拒否している
# ファイル（~/.ssh 等）も --body-file などで読めてしまい、GitHubへ送られる。
# ファイルを読むオプション（--body-file・-F・--field key=@file・--input・--recover）と入力リダイレクト（<）の
# パスを実体（シンボリックリンクの先）まで解決し、プロジェクト配下（.env・secrets を除く）・$TMPDIR・
# /tmp/claude*（スクラッチパッド）以外なら拒否する。sandboxの外で実行されるコマンド置換も拒否する。
GH_FILE_REASON=$(printf '%s' "$CMD" | perl -0e '
  use strict;
  use warnings;
  use Cwd qw(abs_path);

  my $cmd = do { local $/; <STDIN> };
  exit 0 unless $cmd =~ /\A\s*(?:\w+=\S*\s+)*gh(?:\s|\z)/;

  (my $outside_single_quotes = $cmd) =~ s/\x27[^\x27]*\x27//g;
  if ($outside_single_quotes =~ /\$\(|`/) {
    print "コマンド置換（\$(...)・`...`）";
    exit 0;
  }

  # 引用符を外して、単語と演算子に分ける
  my @tokens;
  while (1) {
    $cmd =~ /\G\s+/gc;
    last if (pos($cmd) // 0) >= length $cmd;
    if ($cmd =~ /\G(\d*[<>]&\S*|&>>?|\d*<<<|\d*<<|\d*<|\d*>>?|[|;&]+)/gc) {
      push @tokens, { op => $1 };
      next;
    }
    my ($word, $matched) = ("", 0);
    while (1) {
      if    ($cmd =~ /\G\x27([^\x27]*)\x27/gc)   { $word .= $1; }
      elsif ($cmd =~ /\G"((?:\\.|[^"\\])*)"/gc)  { (my $s = $1) =~ s/\\(.)/$1/gs; $word .= $s; }
      elsif ($cmd =~ /\G\\(.)/gcs)               { $word .= $1; }
      elsif ($cmd =~ /\G([^\s\x27"\\<>|;&]+)/gc) { $word .= $1; }
      else  { last; }
      $matched = 1;
    }
    last unless $matched;
    push @tokens, { word => $word };
  }

  my @paths;
  for (my $i = 0; $i < @tokens; $i++) {
    my $next_word = sub {
      return undef unless $i + 1 < @tokens && exists $tokens[$i + 1]{word};
      return $tokens[++$i]{word};
    };
    if (exists $tokens[$i]{op}) {
      if ($tokens[$i]{op} =~ /\A\d*<\z/) {
        my $p = $next_word->();
        push @paths, $p if defined $p;
      }
      next;
    }
    my $w = $tokens[$i]{word};
    my ($value, $is_field);
    if    ($w =~ /\A--(?:body-file|input|recover)=(.*)\z/s) { $value = $1; }
    elsif ($w =~ /\A--(?:body-file|input|recover)\z/)       { $value = $next_word->(); }
    elsif ($w =~ /\A--field=(.*)\z/s)                       { ($value, $is_field) = ($1, 1); }
    elsif ($w eq "--field" || $w eq "-F")                   { ($value, $is_field) = ($next_word->(), 1); }
    elsif ($w =~ /\A-F(.+)\z/s)                             { ($value, $is_field) = ($1, 1); }
    next unless defined $value;
    # gh api の -F key=@file はファイルを読み、-F key=value は読まない。gh pr create 等の -F はファイルを読む
    if ($is_field) {
      if    ($value =~ /\A[^=]*=@(.*)\z/s) { $value = $1; }
      elsif ($value =~ /=/)                { next; }
    }
    next if $value eq "-";
    push @paths, $value;
  }

  my $cwd = $ENV{HOOK_CWD} || $ENV{PWD} || ".";
  my %vars = (
    HOME               => $ENV{HOME},
    TMPDIR             => $ENV{TMPDIR},
    CLAUDE_PROJECT_DIR => $ENV{CLAUDE_PROJECT_DIR},
    PWD                => $cwd,
  );

  # シンボリックリンクを解決した絶対パスを返す。存在しない部分はそのまま後ろに付ける
  my $real = sub {
    my $p = shift;
    $p = "$cwd/$p" unless $p =~ m{\A/};
    my @parts = grep { length && $_ ne "." } split m{/}, $p;
    my $n = @parts;
    $n-- while $n > 0 && !-e "/" . join("/", @parts[0 .. $n - 1]);
    my $base = $n ? abs_path("/" . join("/", @parts[0 .. $n - 1])) : "/";
    return undef unless defined $base;
    my @rest = @parts[$n .. $#parts];
    # 存在しない部分の .. は実体を解決できないため拒否する
    return undef if grep { $_ eq ".." } @rest;
    $base = "" if $base eq "/";
    return join("/", $base, @rest) || "/";
  };
  my $under = sub {
    my ($p, $root) = @_;
    return defined $root && length $root && ($p eq $root || index($p, "$root/") == 0);
  };
  my $project = $ENV{CLAUDE_PROJECT_DIR} ? $real->($ENV{CLAUDE_PROJECT_DIR}) : undef;
  my $tmpdir  = $ENV{TMPDIR} ? $real->($ENV{TMPDIR}) : undef;

  for my $orig (@paths) {
    my $p = $orig;
    $p =~ s{\A~(?=/|\z)}{$ENV{HOME}};
    for my $name (keys %vars) {
      my $v = $vars{$name};
      next unless defined $v && length $v;
      $p =~ s/\$\{$name\}|\$$name(?![A-Za-z0-9_])/$v/g;
    }
    # 展開できない変数を含むパスは、実際に読むファイルを判断できないため拒否する
    if ($p =~ /\$/) { print $orig; exit 0; }
    my $r = $real->($p);
    if (!defined $r) { print $orig; exit 0; }
    next if $r =~ m{\A/(?:private/)?tmp/claude(?:-[^/]*)?(?:/|\z)};
    next if $under->($r, $tmpdir);
    if ($under->($r, $project)) {
      my @rel = grep { length } split m{/}, substr($r, length $project);
      my $secret = (@rel && $rel[0] eq "secrets")
        || grep { /\A\.env(?:\..*)?\z/ && $_ ne ".env.example" } @rel;
      next unless $secret;
    }
    print $orig;
    exit 0;
  }
')
if [ -n "$GH_FILE_REASON" ]; then
  deny "gh は sandbox.excludedCommands の対象でsandboxの外で動くため、プロジェクト配下（.env・secrets を除く）・\$TMPDIR・スクラッチパッド（/tmp/claude*）以外のファイルは読ませられません（対象: ${GH_FILE_REASON}）。本文は \$TMPDIR かスクラッチパッドにファイルを書いて --body-file で渡してください。"
fi
