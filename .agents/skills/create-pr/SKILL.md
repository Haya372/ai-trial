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

`verify-behavior` スキルで記録した確認結果を、同スキルの「ステップ 5: PRに書く」に沿って本文に書く。スクリーンショットのPR artifactは、PRを作成した後に発行する。

## 命名規則

- **タイトル**: 英語で書く（例: `feat: Add PR template`）
- **概要など本文**: 日本語で書く
- **リポジトリ内のファイルへのリンク**: 絶対URLで書く。相対パスはPRのURLを基準に解決され、リンク切れになる
  - PRで追加・変更したファイル: `https://github.com/<owner>/<repo>/blob/<PRのブランチ名>/<path>`（`blob/main` では、追加したファイルはマージ前に404になり、変更したファイルは変更前の内容を表示する）
  - それ以外のファイル: `https://github.com/<owner>/<repo>/blob/main/<path>`

## コマンド

> **注意**: `git -C <path>` は allowlist にマッチしないため使わない。カレントディレクトリがプロジェクトルートなら `git push` などをそのまま実行する。パス移動が必要な場合は `cd <path> && git <command>` の形にする。

### mainに追従する

PRを作成する前に、mainの更新をrebaseで取り込む。`git fetch` は他のコマンドと連結せず単独で実行する。

```bash
git fetch origin main
git merge-base --is-ancestor origin/main HEAD
```

終了コードが0なら取り込み済みなので、次の「PRを作成する」へ進む。0以外なら、rebaseし、衝突があれば解消する。

```bash
git rebase origin/main
```

Claude Codeで、取り込む変更に `.agents/skills`・`.claude/settings.json`・`.claude/hooks` のファイルが含まれる場合は、sandbox 内では書き込めずに失敗するため、ユーザーにプロンプトで `! git rebase origin/main` を実行するよう依頼する。途中で失敗した場合は、先に `git rebase --abort` で戻す。

rebaseした後は、衝突がなかった場合も、`mise exec -- pnpm generate` で生成コードを作り直し、変更したアプリのビルド・テスト・lintが通ることを確かめてからpushする。rebase前にpushしていたブランチは `git push --force-with-lease` でpushする。

### PRを作成する

選択したテンプレートの各セクションを実際の値で埋めてbodyを構築する。

body ファイルは、Write ツールでスクラッチパッドディレクトリ（システムプロンプトに記載の絶対パス）に作成し、その絶対パスを `--body-file` に渡す。

```bash
# ※ --body "$(cat <<EOF ... EOF)" はsandbox環境で不安定なため使わない
# 事前に Write ツールで <scratchpad>/pr-body.md を作成する（テンプレートのセクションを埋める）

gh pr create \
  --title "<type>: <English title>" \
  --body-file "<scratchpad>/pr-body.md"
```

## チェックリスト

- [ ] PR作成前にmainをrebaseで取り込み、生成コードの再生成・ビルド・テスト・lintを通したか
- [ ] テンプレートの全セクションが埋まっているか
- [ ] タイトルが英語かつコミットメッセージ規約に沿っているか（`feat:` / `fix:` / `chore:` など）
- [ ] Issue番号が正しく参照されているか
- [ ] Issueの受け入れ条件（taskのIssueでは完了条件）ごとに、振る舞いの確認方法と確認結果を書いたか。確かめられなかった振る舞いを理由とともに「未確認」と書いたか
- [ ] 本文に書いた根拠（「仕様で決まっている」「この呼び出しでは〜になる」など）を、参照先のコード・仕様書を読み直して確かめたか
