#!/usr/bin/perl
# sandbox-command-guard.sh から呼ぶ。標準入力のコマンドが gh で、sandbox の外で読み書きすると
# sandbox の制限を迂回できるファイルを使う場合に、その理由を標準出力に書く（問題がなければ何も書かない）。
#
# gh は sandbox.excludedCommands の対象で sandbox の外で動く。gh 自身のオプション
# （--body-file・-F・--input・gist create の位置引数など）や、シェルの展開・リダイレクトを通じて、
# sandbox が読み取りを拒否しているファイル（~/.ssh 等）を GitHub へ送れてしまう。
# オプションごとの解釈は gh のバージョンで変わり漏れやすいため、次の方針で判定する。
# - シェルが hook の想定と違うパスに展開しうる書き方（置換・glob・ブレース・~user・未知の変数）と
#   入力リダイレクトは、それだけで拒否する
# - 残った単語とその部分文字列（--opt=値・key=@値・-xF値 の値）のうち、存在するファイルを
#   実体（シンボリックリンクの先）まで解決し、許可する場所の外なら拒否する
# - 出力リダイレクトの書き込み先も、許可する場所の外なら拒否する
# 許可する場所は、プロジェクト配下（.env・secrets を除く）と、このプロジェクトのスクラッチパッド。
use strict;
use warnings;
use Cwd qw(abs_path);
use Errno ();

my $cmd = do { local $/; <STDIN> };
my $cwd = $ENV{HOOK_CWD} || $ENV{PWD} || ".";
my $home = $ENV{HOME} // "";
my $project_dir = $ENV{CLAUDE_PROJECT_DIR} // "";
my %vars = (HOME => $home, CLAUDE_PROJECT_DIR => $project_dir, PWD => $cwd);

my $reason;
my $mark = sub { $reason //= shift };
my $var = sub {
  my $name = shift;
  return $vars{$name} if exists $vars{$name} && length $vars{$name};
  $mark->("展開する値を判断できない変数（\$$name）");
  return "";
};

# シェルと同じ規則で単語に分ける。展開を再現できない書き方は $mark で記録する
my (@words, @outputs);
my $expect_output = 0;
pos($cmd) = 0;
while (1) {
  $cmd =~ /\G\s+/gc;
  last if (pos($cmd) // 0) >= length $cmd;

  if ($cmd =~ /\G\d*>&(?:\d+-?|-)/gc) { next; }    # 2>&1 等の複製
  if ($cmd =~ /\G(?:&>>?|\d*>>?[|&]?)/gc) { $expect_output = 1; next; }
  if ($cmd =~ /\G\d*<[<>&]*/gc) { $mark->("入力リダイレクト（<）"); next; }
  if ($cmd =~ /\G[()]/gc) { $mark->("サブシェル・プロセス置換（(...)）"); next; }
  if ($cmd =~ /\G[|;&]+/gc) { next; }    # 連結はチェック 2 で拒否する

  my $start = pos($cmd);
  my $word = "";
  while (1) {
    if ($cmd =~ /\G\$\x27(?:\\.|[^\x27\\])*\x27?/gcs) { $mark->("\$'...'"); }
    elsif ($cmd =~ /\G\x27([^\x27]*)\x27/gc) { $word .= $1; }
    elsif ($cmd =~ /\G\x27/gc) { $mark->("閉じていない引用符"); last; }
    elsif ($cmd =~ /\G"/gc) {
      while (1) {
        if ($cmd =~ /\G"/gc) { last; }
        elsif ($cmd =~ /\G\\([\$`"\\\n])/gc) { $word .= $1; }
        elsif ($cmd =~ /\G\$\{(\w+)\}/gc || $cmd =~ /\G\$([A-Za-z_]\w*)/gc) { $word .= $var->($1); }
        elsif ($cmd =~ /\G\$\(/gc) { $mark->("コマンド置換（\$(...)）"); }
        elsif ($cmd =~ /\G`/gc) { $mark->("コマンド置換（`...`）"); }
        elsif ($cmd =~ /\G\$/gc) { $mark->("ダブルクォート内の \$"); }
        elsif ($cmd =~ /\G([^"\\\$`]+|\\)/gc) { $word .= $1; }
        else { $mark->("閉じていない引用符"); last; }
      }
    }
    elsif ($cmd =~ /\G\\(.)/gcs) { $word .= $1; }
    elsif ($cmd =~ /\G\$\{(\w+)\}/gc || $cmd =~ /\G\$([A-Za-z_]\w*)/gc) { $word .= $var->($1); }
    elsif ($cmd =~ /\G\$\(/gc) { $mark->("コマンド置換（\$(...)）"); }
    elsif ($cmd =~ /\G\$/gc) { $mark->("引用符の外の \$"); }
    elsif ($cmd =~ /\G`/gc) { $mark->("コマンド置換（`...`）"); }
    elsif ($cmd =~ /\G~/gc) {
      # ~ と ~/ だけを展開する。=~/ も、シェルによっては展開されるため同じ扱いにする
      if (($word eq "" || $word =~ /=\z/) && $cmd =~ /\G(?=\/|\s|\z)/gc) { $word .= $home; }
      else { $mark->("~user・語中の ~"); }
    }
    elsif ($cmd =~ /\G[*?\[\]{}!^]/gc) { $mark->("glob・ブレース展開（* ? [ ] { } ! ^）"); }
    elsif ($cmd =~ /\G([^\s\x27"\\<>|;&()\$`~*?\[\]{}!^]+)/gc) { $word .= $1; }
    else { last; }
  }
  my $raw = substr($cmd, $start, pos($cmd) - $start);
  if ($expect_output) { push @outputs, $word; $expect_output = 0; next; }
  push @words, { value => $word, raw => $raw };
}

# 先頭の環境変数代入を飛ばした最初の単語が gh のときだけ判定する
shift @words while @words && $words[0]{raw} =~ /\A\w+=/;
exit 0 unless @words && $words[0]{raw} eq "gh";
if (defined $reason) { print $reason; exit 0; }

# 権限などで存在を確かめられないパスは、存在するものとして扱う
my $exists = sub {
  return 1 if -e $_[0];
  return !($!{ENOENT} || $!{ENOTDIR});
};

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
  # 存在しない部分の .. は実体を解決できない
  return undef if grep { $_ eq ".." } @rest;
  $base = "" if $base eq "/";
  return join("/", $base, @rest) || "/";
};

my $project = length $project_dir ? $real->($project_dir) : undef;
(my $slug = $project_dir) =~ s/[^A-Za-z0-9]/-/g;
my $scratch_parent = $ENV{SANDBOX_COMMAND_GUARD_SCRATCH_PARENT} || "/tmp/claude-$<";
$scratch_parent = $real->($scratch_parent) // $scratch_parent;

my $allowed = sub {
  my $r = shift;
  if (defined $project && ($r eq $project || index($r, "$project/") == 0)) {
    my @rel = grep { length } split m{/}, substr($r, length $project);
    my $secret = (@rel && $rel[0] eq "secrets")
      || grep { /\A\.env(?:\..*)?\z/ && $_ ne ".env.example" } @rel;
    return !$secret;
  }
  return length $slug && $r =~ m{\A\Q$scratch_parent\E/\Q$slug\E/[^/]+/scratchpad(?:/|\z)};
};

# 書き込み先は、存在しなくても許可する場所の中に限る
for my $target (@outputs) {
  next if $target =~ m{\A/dev/(?:null|stdout|stderr)\z};
  my $r = $real->($target);
  if (!defined $r || !$allowed->($r)) { print "書き込み先 $target"; exit 0; }
}

for my $w (@words[1 .. $#words]) {
  my $v = $w->{value};
  my @candidates = ($v);
  # --opt=値・key=値・--field=key=@値 の、各 = より後ろ
  while ($v =~ /=/g) { push @candidates, substr($v, pos($v)); }
  push @candidates, map { /\A@(.*)\z/s ? $1 : () } @candidates;
  # まとめたショートオプション（-wF<値>）の値
  if ($v =~ /\A-([A-Za-z]+)/) {
    push @candidates, map { substr($v, 1 + $_) =~ s/\A=//r } 1 .. length $1;
  }
  for my $c (grep { length && $_ ne "-" } @candidates) {
    my $abs = $c =~ m{\A/} ? $c : "$cwd/$c";
    my $r = $real->($c);
    # 名前で判定する .env・secrets は、存在しなくても拒否する
    if (defined $r && defined $project && index($r, "$project/") == 0 && !$allowed->($r)) {
      print $c;
      exit 0;
    }
    next unless $exists->($abs);
    if (!defined $r || !$allowed->($r)) { print $c; exit 0; }
  }
}
