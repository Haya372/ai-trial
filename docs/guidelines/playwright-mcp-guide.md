# Playwright MCP 利用ガイド

## 概要

AIコーディングエージェント（Claude Codeなど）が、実装後のUI動作確認をブラウザ上で自律的に行うためのMCPサーバー。
ページ遷移・クリック・スクリーンショット取得などをエージェントから直接実行できる。

設定は `.mcp.json` にあり、リポジトリをチェックアウトしたエージェントは自動的に利用可能になる。

## セキュリティ上の制約

任意のURLへのアクセスを許可すると、意図しない外部サイトへのアクセスや認証情報の漏洩につながるリスクがある。
そのため `.mcp.json` では `--allowed-origins` オプションでアクセス先を `http://localhost:*` / `http://127.0.0.1:*` に限定している。

```json
"--allowed-origins",
"http://localhost:*;http://127.0.0.1:*"
```

これにより、ローカルで起動した `apps/web`（`http://localhost:<WEB_PORT>`、バックエンドAPIは同一オリジンから `/api` にプロキシされる）とmock IdPへのアクセスのみを許可し、外部ホストへのアクセスは `net::ERR_BLOCKED_BY_CLIENT` として拒否される。

### 注意: セキュリティ境界ではない

Playwright MCP公式ドキュメントの記載どおり、`--allowed-origins` / `--blocked-origins` は**厳密なセキュリティ境界としては機能しない**（リダイレクトには影響しないなどの制約がある）。
あくまで誤操作による意図しない外部アクセスを防ぐための便宜的な制御であり、機密情報を扱う操作をエージェントに任せる場合は別途レビューが必要。

## 利用方法

Claude Codeでは `.mcp.json` の設定により、セッション起動時に自動でPlaywright MCPサーバーが起動する。
実装後のUI確認では、以下のようなツールを使う。

- `browser_navigate` — 指定URLへ遷移する
- `browser_snapshot` / `browser_take_screenshot` — 画面状態を取得する
- `browser_click` / `browser_type` — 要素の操作を行う

### 環境を起動して確認する

環境一式の起動・停止には、`make dev/*` が呼ぶ `scripts/dev-env.sh` を直接実行する（理由は「Claude Codeのサンドボックスで環境を起動する」を参照）。

1. `bash scripts/dev-env.sh up` で、自分のworktreeの環境一式を起動する。最後に出力される `環境を起動しました: http://localhost:<WEB_PORT>` のURLが確認先になる。起動済みの場合は `bash scripts/dev-env.sh status` の `WEB_PORT` で確かめる
2. Goのコードを変えた後は `bash scripts/dev-env.sh restart-backend` でバックエンドを作り直す。フロントエンドの変更はすぐ反映される
3. `browser_navigate` で `http://localhost:<WEB_PORT>` の対象ページに遷移し、実装した変更が意図通り表示・動作するかを確認する
4. 確認が終わったら `bash scripts/dev-env.sh down` で停止する

ポートの割り当てとコマンドの詳細はルートの `README.md` の「複数のworktreeで同時に動かす」を参照。

### 複数のworktreeで並列に確認する

`.mcp.json` の `--isolated` により、Playwright MCPのブラウザはプロファイル（Cookieを含む）をメモリだけに持つ。Claude Codeのセッションごとに別のブラウザになるため、他のworktreeのセッションとログイン状態は混ざらない。セッションを終えるとログイン状態は消えるため、次のセッションではログインし直す。

1つのブラウザの中では、Cookieはポートが違っても `localhost` の間で共有される。ログインのCookie（`session_id`）も共有されるため、同じブラウザで別のworktreeの画面にログインすると、元のworktreeの画面はログアウトした状態になる。

- Playwright MCPでは、自分のworktreeの `WEB_PORT` とmock IdPのポート（`MOCK_IDP_PORT`）だけを開く
- 人がブラウザで複数のworktreeに同時にログインする場合は、worktreeごとに別のブラウザのプロファイル（Chromeのユーザー、Firefoxのコンテナなど）を使う

### Claude Codeのサンドボックスで環境を起動する

`scripts/dev-env.sh` は、サンドボックスの中では次の制約に当たり失敗する。

| 制約 | 失敗する処理 |
|---|---|
| ポートの待ち受けを許可していない（`Operation not permitted`） | バックエンド・フロントエンドの起動 |
| Dockerのソケット（`~/.docker/run/docker.sock`）に接続できない。`sandbox.excludedCommands` の `docker *` は、`mise exec -- docker compose` のように他のコマンドから呼ぶと効かない | PostgreSQL・Redis・mock IdPの起動 |
| `ps` を実行できず、前のコマンドで起動したプロセスを見られない | `status`・`down`・`restart-backend` がサーバーを見つけられない |

このため `.claude/settings.json` の `sandbox.excludedCommands` で、`bash scripts/dev-env.sh *` をサンドボックスの外で実行している。このコマンドはworktreeのコード（`scripts/dev-env.sh`・バックエンド・フロントエンドなど）をサンドボックスの外で動かすため、`permissions.ask` で実行のたびにユーザーに確認する。ユーザーは、エージェントがこれらのファイルを意図しない内容に書き換えていないかを確かめてから許可する。

Claude Codeでは次のとおり実行する。

- `bash scripts/dev-env.sh <サブコマンド>` を、他のコマンドと連結せず単独で実行する。`excludedCommands` はコマンド単独で実行したときだけ効く
- `make dev/*` は使わない。`excludedCommands` のパターンに一致せずサンドボックスの中で動くうえ、Preztoのように `make` をzshの自動読み込みの関数にしている環境では、Claude Codeのシェルで `make` が `function definition file not found` で失敗する

E2Eテスト（`mise exec -- pnpm --filter e2e test`）は、Claude Codeのサンドボックスの中では実行できない。サンドボックスの中からは `localhost` のサーバーに接続できず、起動済みの環境があってもPlaywrightが自分でサーバーを起動しようとして、ポートの待ち受けで失敗するため。E2Eテストはユーザーにターミナルで実行するよう依頼する。

## トラブルシューティング

### 初回起動が遅い / ブラウザがダウンロードされる

初回実行時にPlaywrightが対象ブラウザ（Chromiumなど）をダウンロードするため時間がかかる。以降はキャッシュされる。

### `net::ERR_BLOCKED_BY_CLIENT` が意図せず出る

`localhost`・`127.0.0.1` 以外のホストにアクセスしようとしていないか確認する。`.mcp.json` の `--allowed-origins` が許可するのは `localhost`・`127.0.0.1` の全ポートだけ。
