---
name: create-pr
description: GitHubにPRを作成するとき。
---

# PR 作成スキル

## テンプレートの選択

PRのタイトルのtypeに対応するテンプレートを読み込み、その構成で本文を書く。

| type | テンプレート |
|---|---|
| `feat` | `.github/PULL_REQUEST_TEMPLATE.md` |
| `fix` | `.github/PULL_REQUEST_TEMPLATE/bug.md` |
| `refactor` | `.github/PULL_REQUEST_TEMPLATE/refactoring.md` |
| 上記以外 | `.github/PULL_REQUEST_TEMPLATE/task.md` |

## 振る舞いの確認結果を書く

`feat`・`fix` のPRでは、`implementation` スキルの「振る舞いを確認する」で記録した結果を、テンプレートの「振る舞いの確認結果」の表に書く。

- Issueの受け入れ条件ごとに1行以上書く。受け入れ条件のうち確認結果の行がないものを残さない
- 確認方法・確認結果の欄は、`implementation` スキルの「確認方法を選ぶ」「確認結果を記録する」の表に沿って書く。確かめられなかった振る舞いは「未確認（理由）」と書き、未実行の確認を「期待どおり」と書かない
- スクリーンショットを保存した場合は、PRを作成した後に、確認結果の表を本文にしたMarkdownファイルと一緒にPR artifactとして添付し、確認方法の欄にartifact名 `振る舞いの確認結果` を書く。`gh pr-artifact` 拡張のインストールと、Claude Codeで `gh` を単独で実行する理由は `ui-mock` スキルの「前提」「ステップ 4」を参照

  ```bash
  gh pr-artifact publish <PR番号> "<スクラッチパッド>/behavior-results.md#振る舞いの確認結果" --attach "<スクラッチパッド>/<スクリーンショット>.png#<振る舞いの要約>"
  ```

## 命名規則

- **タイトル**: 英語で書く（例: `feat: Add PR template`）
- **概要など本文**: 日本語で書く
- **リポジトリ内のファイルへのリンク**: 絶対URLで書く。相対パスはPRのURLを基準に解決され、リンク切れになる
  - PRで追加・変更したファイル: `https://github.com/<owner>/<repo>/blob/<PRのブランチ名>/<path>`（`blob/main` では、追加したファイルはマージ前に404になり、変更したファイルは変更前の内容を表示する）
  - それ以外のファイル: `https://github.com/<owner>/<repo>/blob/main/<path>`

## コマンド

> **注意**: `git -C <path>` は allowlist にマッチしないため使わない。カレントディレクトリがプロジェクトルートなら `git push` などをそのまま実行する。パス移動が必要な場合は `cd <path> && git <command>` の形にする。

選択したテンプレートの各セクションを実際の値で埋めてbodyを構築する。

body ファイルは、Write ツールでスクラッチパッドディレクトリ（システムプロンプトに記載の絶対パス）に作成し、その絶対パスを `--body-file` に渡す。

`gh` はsandbox外で実行されるため、`$TMPDIR` の値がsandbox内と異なり、`$TMPDIR/pr-body.md` を渡すと「no such file or directory」で失敗する。

```bash
# ※ --body "$(cat <<EOF ... EOF)" はsandbox環境で不安定なため使わない
# 事前に Write ツールで <scratchpad>/pr-body.md を作成する（テンプレートのセクションを埋める）

gh pr create \
  --title "<type>: <English title>" \
  --body-file "<scratchpad>/pr-body.md"
```

## チェックリスト

- [ ] テンプレートの全セクションが埋まっているか
- [ ] タイトルが英語かつコミットメッセージ規約に沿っているか（`feat:` / `fix:` / `chore:` など）
- [ ] Issue番号が正しく参照されているか
- [ ] `feat`・`fix` のPRで、Issueの受け入れ条件ごとに振る舞いの確認方法と確認結果を書いたか。確かめられなかった振る舞いを理由とともに「未確認」と書いたか
- [ ] 本文に書いた根拠（「仕様で決まっている」「この呼び出しでは〜になる」など）を、参照先のコード・仕様書を読み直して確かめたか
