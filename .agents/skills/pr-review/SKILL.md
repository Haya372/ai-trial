---
name: pr-review
description: PRをレビューしてインラインコメントを投稿するとき。「PRをレビューする」「PRレビューをする」のような発言や、開発フローの「7. PRレビュー」で呼び出す。
---

# PRレビュースキル

## 目的

PRの要件・仕様・既存のレビュースレッドと照らし合わせて指摘を絞り込み、インラインコメントとして投稿する。

---

## 手順

### ステップ 1: 文脈を集める

```bash
gh pr view <PR番号> --json number,title,body,headRefOid,headRefName,baseRefName,closingIssuesReferences
```

PR番号が会話から分からない場合は、`<PR番号>` を省略して現在のブランチのPRを取得する。

以下を読む。

- PRに紐づくIssue（`closingIssuesReferences`、またはPR本文の `#NN`）の要件・受け入れ条件。Issueが親Issueを持つ場合は親Issueも読む
- 該当する仕様書（`docs/spec/`）と設計ドキュメント（`docs/design/`）。Issue・PR本文に記載がない場合は、変更したファイルの機能名で `docs/spec/` を検索する
- 既存のレビューとスレッド

```bash
bash scripts/fetch-pr-review-threads.sh <PR番号> >| "$TMPDIR/pr-<PR番号>-threads.json"
```

出力の `threads[].is_resolved` でスレッドの解決状態を、`threads[].needs_reply` でPRの作成者が返信していないコメントがあるかを確認する。`needs_reply` が `false` のスレッドは、作成者が最後に返信している（対応済み、または対応しない理由を説明済み）。

### ステップ 2: レビュー対象の差分を決める

ベースブランチとPRのコミットを取得する。ブランチは切り替えない（PRのブランチを別のworktreeで開いていても動くようにするため）。

```bash
git fetch origin <baseRefName> pull/<PR番号>/head
```

以降の手順では、作業ツリーやHEADではなく、ステップ1の `headRefOid` をPRの内容として扱う。ファイルは `git show <headRefOid>:<path>` で読み、呼び出し元は `git grep <pattern> <headRefOid>` で探す。

ステップ1の出力の `last_review_commit_id` で、上の行から順に当てはまる条件の対象を使う。

| 条件 | 対象 |
|---|---|
| `last_review_commit_id` が `null`（初回） | `git diff origin/<baseRefName>...<headRefOid>` |
| `git merge-base --is-ancestor <last_review_commit_id> <headRefOid>` が失敗する（リベース・force-push後） | `git diff origin/<baseRefName>...<headRefOid>` と、未解決のスレッド |
| `git log --merges --format='%H %P' <last_review_commit_id>..<headRefOid>` の各行の3つ目（mergeした側の親）のどれかで、`git merge-base --is-ancestor <その親> origin/<baseRefName>` が失敗する（ベースブランチ以外のブランチをmerge済み） | `git diff origin/<baseRefName>...<headRefOid>` と、未解決のスレッド |
| `git log --merges <last_review_commit_id>..<headRefOid>` が1件以上出力する（ベースブランチだけをmerge済み） | 下記の「merge後の対象」と、未解決のスレッド |
| 上のどれにも当たらない | `git diff <last_review_commit_id>..<headRefOid>` と、未解決のスレッド |

merge後も差分全体を対象にしない。前回までのレビューで対象にした行を毎回読み直すと、そのたびに新しい指摘が出て、レビューが収束しない。

merge後の対象は、次の3つである。

| 対象 | 求め方 |
|---|---|
| 前回のレビュー以降に、PRのブランチで作ったコミットの変更 | `git log --first-parent --no-merges -p <last_review_commit_id>..<headRefOid>` |
| mergeの衝突の解消 | `git log --first-parent --merges --format=%H <last_review_commit_id>..<headRefOid>` の各コミットを `git show --remerge-diff <コミット>` で表示する |
| ベースブランチの変更で壊れるPRの記述・コード | `git diff --name-only $(git merge-base origin/<baseRefName> <last_review_commit_id>) $(git merge-base origin/<baseRefName> <headRefOid>)` で、取り込んだ変更のファイルを出す。PRの変更行（`git diff origin/<baseRefName>...<headRefOid>`）が、そのファイルや、そのファイルで変わった関数・パス・規則を参照していないか確かめる。逆に、取り込んだ変更が、PRで変えた関数・パス・規則の変更前の名前を参照していないかを `git grep` で確かめる |

指摘する行番号は、`git diff origin/<baseRefName>...<headRefOid>` の同じ変更の行で確かめる（コミットごとのパッチの行番号は、後のコミットでずれる）。

2回目以降で `last_review_commit_id` からの差分を対象にする場合も、変更した関数・コンポーネント・型の呼び出し元と依存先を `git grep` で探し、変更による影響（共有の状態・フック・インターフェースの変化）を確認する。

### ステップ 3: 観点ごとにレビューする

以下の観点で指摘を集める。

| 観点 | 確認方法 |
|---|---|
| 要件・スコープ | Issueの要件・受け入れ条件をすべて満たしているか。要件と無関係な変更が含まれていないか |
| 振る舞いの確認結果 | `verify-behavior` スキルの「ステップ 5: PRに書く」のセクションに、Issueの受け入れ条件（taskのIssueでは完了条件）の結果ごとに行があるか。行のない受け入れ条件、確認方法が受け入れ条件の結果を確かめていない行（例: 画面の表示が結果なのに、APIのテストだけを書いている）、理由のない「未確認」、`fix` のPRで修正前の結果が空または「不具合が起きた（起きた内容）」「未確認（理由）」のどちらでもない行を指摘する。指摘はPR本文の行ではなく、その受け入れ条件を実装した変更行にインラインで書く。その受け入れ条件を実装した変更行がない場合は、ステップ5の `body` に「振る舞いの確認結果」の見出しを置いて書く |
| 仕様 | 振る舞いが仕様書の記述に沿っているか |
| 正しさ | Claude Codeでは `code-review` スキルを `--comment` なしで呼ぶ（例: `code-review high <PR番号>`）。`--max-findings` は指定しない（指定すると、`--max-findings default` を渡すまで以降の `/code-review` にも設定が残る）。それ以外のツールでは、対象の差分の変更ごとに、境界値・null・エラー時の分岐・並行実行で誤った結果になる入力がないかをコードを辿って確認する |
| セキュリティ | Claude Codeで、現在のブランチ（`git branch --show-current`）が `headRefName` と一致し、HEADが `headRefOid` と一致する場合は `/security-review` を実行する（`/security-review` は現在のブランチの差分をレビューする）。それ以外の場合は、対象の差分を、変更したファイルが当たる下表の行の参照先にある「セキュリティ」に沿って確認する。当たる行の参照先のどれにも「セキュリティ」がないファイル（どの行にも当たらないファイルを含む）は、`docs/guidelines/tooling-review-criteria.md` の「セキュリティ」に沿って確認する |
| ガイドライン | 変更したファイルの種類に応じて参照する（下表） |
| テスト | `docs/guidelines/test-guidelines.md` に沿って、テストケースの網羅とテストの品質を確認する |

| 変更したファイル | 参照するレビュー観点 |
|---|---|
| `apps/backend/`・`packages/schema/` | `docs/guidelines/backend-review-criteria.md` |
| `apps/web/`・`packages/ui/` | `docs/guidelines/frontend-review-criteria.md` |
| Markdownドキュメント・スキル | `docs/guidelines/document-review-criteria.md` |
| `docs/prd/`・`docs/spec/` | `docs/guidelines/prd-spec-review-criteria.md` |
| 拡張子が `.go`・`.sql`・`.ts`・`.tsx`・`.css`・`.html`・`.md` 以外のファイル | `docs/guidelines/tooling-review-criteria.md` |

1つのファイルが複数の行に当たる場合（`apps/web/package.json` など）は、当たるすべての行の参照先で確認する。

### ステップ 4: 指摘を絞り込む

集めた指摘を1件ずつ、以下の表の上の行から順に当てはめて扱いを決める。

| 指摘の状態 | 扱い |
|---|---|
| 既存スレッドと同じ内容で、そのスレッドが解決済み | 除く |
| 既存スレッドと同じ内容で、`last_comment_is_pr_review_reply` が `true` | 返信せず、ステップ6の報告で未対応のスレッドとして挙げる（前回のレビューで返信した後、作成者が答えていない） |
| 既存スレッドと同じ内容で、`needs_reply` が `false`、または `unanswered_comments` が依頼・質問を含まないコメント（「了解です」「LGTM」などの相槌、作成者自身のメモ）だけ | 除く。返信の内容でまだ問題が残る場合だけ、そのスレッドへの返信として投稿する |
| 既存スレッドと同じ内容で、`needs_reply` が `true`、かつ `is_outdated` が `true` | `git fetch origin <comments[0].original_commit_id>` を実行してから（リベース後はローカルにないため）、指摘したコードが今どうなっているかを確認する。指摘したコードは、`diff_side` が `RIGHT` なら `git show <original_commit_id>:<path>`、`LEFT` なら `git show $(git merge-base origin/<baseRefName> <original_commit_id>):<path>` の `original_line` 行目にある。問題が残っていれば、そのスレッドへの返信として投稿する。残っていなければ除き、そのスレッドが `pr-review` の指摘（`comments[0].body` が `<!-- pr-review -->` で始まる）ならステップ5でresolveする |
| 既存スレッドと同じ内容で、`needs_reply` が `true`、かつ `is_outdated` が `false` | 新しく投稿せず、ステップ6の報告で未対応のスレッドとして挙げる |
| 過去の `pr-review` のレビュー本文（`reviews[].body`）の「保留した指摘」と同じ内容 | 確信度を判断し直さず、投稿するか除くかをユーザーに確認する。投稿と答えたら投稿する。除くと答えたら、ステップ5で `body` の「除外した指摘」に書く |
| 過去の `pr-review` のレビュー本文の「除外した指摘」と同じ内容 | 除く |
| ステップ2の対象の差分に含まれない行への指摘で、対象の差分の変更が原因ではない | 除く |
| 指摘と同じ箇所・同じ話題の既存スレッドで、PRの作成者が返信に書いた決定（「PDMと合意」「〜と決めた」など）と食い違う | 投稿せず、仕様への質問としてステップ6でユーザーに伝える |
| 仕様書に定められた振る舞いを問題とする指摘 | 投稿せず、仕様への質問としてステップ6でユーザーに伝える |
| 上のどれにも当たらない | 投稿する |

既存スレッドとの照合では、`threads[].path` とファイルが一致するスレッドに加え、`reviews[].body`・`issue_comments[].body` の内容も確認する。

新しい指摘との照合とは別に、未解決のスレッドのうち、`comments[0].body` が `<!-- pr-review -->` で始まり（`pr-review` の指摘）、`needs_reply` が `false` のもの（作成者が返信済み）は、作成者の返信と `headRefOid` のコードを読んで扱いを決める。

| 状態 | 扱い |
|---|---|
| 指摘した問題が解消している、または対応しない理由で問題が起きないことを確認できる | ステップ5でresolveする |
| 作成者の返信に決定（「PDMと合意」「〜と決めた」など）が書かれ、コードがその決定どおりになっている | ステップ5でresolveする。決定に問題があると考える場合は、返信もresolveもせず、仕様への質問としてステップ6でユーザーに伝える |
| 問題が残っている | そのスレッドへの返信として投稿する（resolveしない） |

「投稿する」になった指摘は、該当するコードを読み直して確信度を判断する。

| 確信度 | 基準 | 扱い |
|---|---|---|
| 高 | 問題が起きる入力・状態と、そのときの誤った結果を、コードを辿って具体的に示せる | 投稿する |
| 中 | 問題が起きるかが、コードから読み取れない条件（実行環境・外部APIの挙動・作成者の意図）に依存する | 投稿せず、ステップ5で `body` の「保留した指摘」に書き、確認が必要な指摘としてステップ6でユーザーに伝える |
| 低 | 問題が起きる具体的な条件を示せない、または好みの違い | 除く |

確信度が高の指摘と、既存スレッドへの返信には、重要度を付ける。変更したファイルが当たるステップ3の表の参照先に「重要度」の節があれば、その基準で判断する。当たる参照先が複数あり、どれか1つの基準で必須に当たる場合は必須にする。

| 重要度 | 基準 | 本文の先頭（`<!-- pr-review -->` の次の行） |
|---|---|---|
| 必須 | このままマージすると、誤った結果・データの不整合・セキュリティの問題が起きる。または、承認済みの仕様書・ADR・PRDと矛盾する | `[必須]` |
| 任意 | 必須に当たらない（誤字・表記の揺れ・説明の補足・より良い書き方の提案） | `[任意]` |

指摘が、前回までの `pr-review` の指摘への修正で生じたもの（修正したコミットの変更行への指摘）の場合は、本文に元のスレッドのURLを書く。修正したコミットは、元のスレッドへの作成者の返信にある `コミット: <SHA>` で見分ける。そのSHAが `headRefOid` の祖先でない場合（リベース後）は、元のスレッドと同じファイルで、同じ話題の指摘を、修正で生じたものとみなす。`review-response` スキルは、このURLを見て修正の方式を見直す。

今回そのような必須の指摘がある場合は、前回の `pr-review` の指摘と返信（`threads[].comments[]` のうち、`body` が `<!-- pr-review -->` で始まり、`created_at` が、`reviews[]` のうち `commit_id` が `last_review_commit_id` で本文が `<!-- pr-review -->` で始まるレビューの、最も早い `submitted_at` 以降のもの）に、`[必須]` で元のスレッドのURLを持つものがあるかを確かめる。あれば、ステップ6で方式の見直しを提案する。

### ステップ 5: 投稿する

指摘を1つのレビューとして投稿する。payloadをJSONファイルに書き、その絶対パスを `--input` に渡す。Claude Codeでは、Writeツールでスクラッチパッドディレクトリ（システムプロンプトに記載の絶対パス）に作成する。それ以外のツールでは `$TMPDIR` に作成する。

| 投稿する内容 | `comments` | `body` |
|---|---|---|
| 新しい指摘が1件以上 | 指摘を1件ずつインラインコメントにする | 確認した観点と、重要度ごとの指摘の件数 |
| 新しい指摘が0件で、既存スレッドへの返信が1件以上 | 空配列 | 確認した観点と、問題が残っているとして返信したスレッドの件数 |
| 新しい指摘も既存スレッドへの返信も0件 | 空配列 | 確認した観点を挙げ、「問題なし」と書く |

`body` には、上の内容に続けて、マージできるかを書く。

| 状態 | 書く内容 |
|---|---|
| 新しい必須の指摘、問題が残っているとして返信した必須のスレッド、作成者が返信していない未解決の必須のスレッド、`[必須]`・`[任意]` の印がない未解決のスレッドが1件以上 | 「マージを止める指摘: N件」 |
| 上に当たらず、「保留した指摘」に書いた指摘、または仕様への質問がある | 「保留した指摘・仕様への質問の確認が済むまで、マージ可否を保留します」 |
| 上のどれにも当たらない | 「マージを止める指摘はありません。任意の指摘への対応後、再レビューは不要です」 |

印のない未解決のスレッド（人のレビュワーのコメントなど）は、内容によらず件数に含め、レビュワーがresolveするまでマージを止める。

ステップ4で「保留した指摘」「除外した指摘」に書くと決めた指摘があれば、`body` の末尾にその見出しを置き、1件ずつ `<ファイルパス>:<行>` と指摘の要約を書く。次回のレビューは、この本文と照合して同じ指摘を見分ける。

```json
{
  "commit_id": "<headRefOid>",
  "event": "COMMENT",
  "body": "<!-- pr-review -->\n<確認した観点と、重要度ごとの指摘件数>\n\n<マージできるか>",
  "comments": [
    { "path": "<ファイルパス>", "line": 42, "side": "RIGHT", "body": "<!-- pr-review -->\n<指摘>" }
  ]
}
```

投稿の直前に `gh pr view <PR番号> --json headRefOid --jq .headRefOid` を実行する。ステップ1の `headRefOid` と異なる場合は、レビュー中にpushされているので、ステップ1からやり直す。

```bash
gh api repos/{owner}/{repo}/pulls/<PR番号>/reviews --method POST --input "<payloadの絶対パス>"
```

- 指摘・`body` は日本語で書く。指摘には、問題が起きる具体的な条件と期待する振る舞いを書く
- 複数行への指摘は `start_line` と `line` で範囲を指定する
- 指摘は `body` に書かず、すべてインラインコメントにする（ステップ3の「振る舞いの確認結果」で、実装した変更行がない受け入れ条件への指摘を除く）。差分に含まれない行への指摘（呼び出し元への影響など）は、原因になった変更行にコメントし、影響を受ける箇所をファイルパスと行番号で書く。PRで変更していないファイルだけに関わる指摘は、投稿せずステップ6でユーザーに伝える
- `body` の先頭に `<!-- pr-review -->` を書く。この印のあるレビューだけが、次回のレビューで `last_review_commit_id` の起点になる
- インラインの指摘の本文の先頭にも `<!-- pr-review -->` を書く。次回のレビューで、resolveを判断するスレッドを見分けるために使う
- ステップ4でresolveすると決めたスレッドは、レビューを投稿した後に `gh api graphql -f query='mutation($id: ID!) { resolveReviewThread(input: {threadId: $id}) { thread { isResolved } } }' -f id=<threads[].thread_id>` でresolveする。resolveしたスレッドの件数は `body` にも書く
- 既存スレッドへの返信は、レビューを投稿した後に投稿する。先頭に `<!-- pr-review -->` を書いた本文をpayloadと同じ場所のファイルに書き、`gh api repos/{owner}/{repo}/pulls/<PR番号>/comments/<comment_id>/replies --method POST -F body=@<返信ファイルの絶対パス>` で投稿する（`comment_id` は `threads[].comments[0].id`）。本文をコマンドラインに書くと、バッククォートがシェルのコマンド置換として実行される

### ステップ 6: ユーザーに報告する

以下を報告する。

- 投稿した指摘の重要度ごとの件数とレビューのURL
- マージできるか（ステップ5の `body` に書いた内容）
- ステップ4で方式の見直しを提案すると決めた場合は、指摘ごとの修正を続けず、修正の方式を見直す（仕様書のPRでは、PDMと再合意する）ことの提案
- 仕様への質問（ステップ4で投稿しなかったもの）
- 確信度が中の指摘と、PRで変更していないファイルだけに関わる指摘
- 作成者が返信していない未解決のスレッド
- resolveしたスレッドの件数

---

## チェックリスト

- [ ] Issueの要件・受け入れ条件、仕様書、既存スレッドを読んだか
- [ ] 2回目以降は、差分の起点を `last_review_commit_id` から決めたか（merge後は、PRのブランチのコミット・衝突の解消・取り込んだ変更の影響だけを対象にしたか）
- [ ] 確認結果のない受け入れ条件と、`fix` のPRで修正前の結果のない行を指摘したか
- [ ] 変更したコードの呼び出し元・依存先を確認したか
- [ ] 正しさを確認したか（Claude Codeでは `code-review` を `--comment` なしで呼んだか）
- [ ] 返信済みスレッドと同じ指摘を除いたか
- [ ] 仕様どおりの振る舞いへの指摘を、仕様への質問としてユーザーに伝えたか
- [ ] 返信に書かれた決定と食い違う指摘を、仕様への質問としてユーザーに伝えたか
- [ ] 投稿する指摘の確信度を判断し、高のものだけを投稿したか
- [ ] 投稿する指摘に `[必須]`・`[任意]` を付け、前回の修正で生じた指摘には元のスレッドのURLを書いたか
- [ ] `body` にマージできるかを書いたか（印のない未解決のスレッドを、マージを止める件数に含めたか）
- [ ] 確信度が中の指摘をレビュー本文の「保留した指摘」に書いたか。過去に保留した指摘と同じものは、投稿するか除くかをユーザーに確認したか
- [ ] 指摘をすべてインラインコメントにしたか（実装した変更行がない受け入れ条件への指摘は `body` に書いたか）
- [ ] 指摘が0件の場合に、確認した観点を添えて「問題なし」を投稿したか
- [ ] レビューの `body` とインラインの指摘の先頭に `<!-- pr-review -->` を書いたか
- [ ] 作成者が返信済みの `pr-review` のスレッドを確認し、解消していればresolveしたか
