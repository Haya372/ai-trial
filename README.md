# スケジュール管理Webカレンダーアプリ

見やすさと予定登録のしやすさに特化したWebカレンダーアプリ。

## 概要

既存のカレンダーアプリ（Google Calendar等）の「見づらさ」「登録のしにくさ」を解決する。
月/週ビューでの一覧性、ワンクリックでの素早い登録、予定の共有をコアとして提供する。

## ペルソナ

**さくら（28歳）** — ハイブリッド勤務のマーケター。MTG中に次の予定をすぐ押さえたい。リモート/出社を視覚的に区別したい。

**拓也（42歳）** — 外回り営業部長。朝にその日の流れをパッと把握したい。アポを即登録したい。

## 環境構築

### 必要なツール

| ツール | 用途 |
|---|---|
| [mise](https://mise.jdx.dev/) | ツールバージョン管理 |
| [gh-stack](https://github.com/github/gh-stack) | スタックPR管理（`gh extension install github/gh-stack`） |

### セットアップ手順

```bash
# 1. リポジトリをクローン
git clone <repository-url>
cd ai-trial

# 2. mise でツールをインストール（Node.js, pnpm, gh 等が一括でインストールされる）
mise install

# 3. 依存パッケージをインストール
mise exec -- pnpm install

# 4. git hooks をセットアップ（core.hooksPath が設定済みの環境では解除してから .git/hooks に生成する）
mise exec -- pnpm exec lefthook install --reset-hooks-path

# 5. gh-stack をインストール（スタックPR管理用）
gh extension install github/gh-stack
gh skill install github/gh-stackも

# 6. Claude Code プラグインをインストール（PRレビュー・TDD支援用）
# Claude Code 上で実行する
/plugin install code-review@claude-plugins-official
/plugin install pr-review-toolkit@claude-plugins-official
/plugin install superpowers@claude-plugins-official
```

`git config core.hooksPath` が値を返す既存の環境では、手順4のコマンドを一度実行して `core.hooksPath` を解除する。lefthook は `core.hooksPath` が設定されているとフックを生成しないため、解除しないとフック（gitleaks を含む）が実行されない。

`.claude/settings.json` の `enabledPlugins` はインストール済みプラグインを自動有効化するだけで、未インストールの場合は自動インストールされない（Claude Code の既知の制限）。上記コマンドで各自インストールすること。

### コマンド実行の注意事項

pnpm は corepack 経由で実行するとシグネチャ検証エラーが発生する場合がある。
必ず `mise exec --` を前置して実行すること。

```bash
# OK
mise exec -- pnpm <command>

# NG（シグネチャ検証エラーが発生する可能性あり）
pnpm <command>
```

### 複数のworktreeで同時に動かす

ポートは環境変数で指定する（ADR-048）。1つ目のworktreeは既定値のまま使う。2つ目以降のworktreeでは、他のworktreeと重ならない値をシェルで設定してからサーバーを起動する。

| 環境変数 | 既定値 | 設定が必要な場面 |
|---|---|---|
| `WEB_PORT`・`BACKEND_PORT`・`MOCK_IDP_PORT` | `5173`・`8080`・`9400` | 開発サーバー（フロントエンド・バックエンド・mock IdP）を起動する |
| `E2E_WEB_PORT`・`E2E_BACKEND_PORT`・`E2E_MOCK_IDP_PORT` | `4173`・`8081`・`9401` | E2Eテストを実行する |

バックエンドが使うフロントエンドとmock IdPのURLは、`mise.toml` が `WEB_PORT`・`MOCK_IDP_PORT` から組み立てる。開発サーバーの3つは、起動するサーバーにかかわらず3つとも設定する。

```bash
export WEB_PORT=5273 BACKEND_PORT=8180 MOCK_IDP_PORT=9500
export E2E_WEB_PORT=4273 E2E_BACKEND_PORT=8181 E2E_MOCK_IDP_PORT=9501

# 以降はそれぞれ別のターミナルで、同じ環境変数を設定して実行する
docker compose up -d mock-idp
(cd apps/backend && mise exec -- sh -c 'PORT=$BACKEND_PORT go run ./cmd/server/')
mise exec -- pnpm --filter web dev
mise exec -- pnpm --filter e2e test
```

指定したポートが使用中の場合、サーバーは別のポートに切り替えずにエラーで止まる。

## 他のAIエージェントでの開発

このプロジェクトはClaude Code以外のAIコーディングエージェントでも開発できる。

| ツール | 参照する設定ファイル |
|---|---|
| Claude Code | `CLAUDE.md`（`AGENTS.md` を読み込む） |
| Codex | `AGENTS.md`（標準で自動読み込み） |
| Gemini CLI | `AGENTS.md`（`.gemini/settings.json` で読み込み対象に設定済み） |

プロジェクト共通の規約・開発フロー・制約は `AGENTS.md` に集約している。
Claude Code固有のSubagent/Skillの使い方は `CLAUDE.md` に記載している。

## ドキュメント

- [システム構成](docs/knowledge/architecture.md)
- [開発ガイドライン](docs/guidelines/guidelines.md)
- [ADR](docs/adr/)
