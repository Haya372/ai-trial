# backend

バックエンドAPIサーバー（Go）。

## 環境変数

| 変数名 | 必須 | 説明 |
|---|---|---|
| `DATABASE_URL` | ✓ | PostgreSQL接続URL（`postgresql://` 形式） |
| `REDIS_URL` | ✓ | Redis接続URL（`redis://` 形式） |
| `WEB_APP_ORIGIN` | ✓ | フロントエンドのオリジン（`https://example.com` 形式） |
| `TWO_FACTOR_MASTER_KEYS` | ✓ | 2要素認証の秘密鍵の暗号化とリカバリーコードのHMACに使うマスター鍵。`世代:base64url（パディングなし）の32バイトの鍵` をカンマ区切りで並べる（例: `1:xxxx,2:yyyy`）。新しい暗号化には最大の世代を使う（ADR-051）。本番では `.env.example` と別の値を使う |
| `TRUSTED_PROXIES` | - | 信頼するプロキシのCIDR、カンマ区切り（例: `10.0.0.0/8,192.168.0.1`）。未設定時はプロキシなし |
| `PORT` | - | リッスンポート（デフォルト: `8080`） |
| `METRICS_BEARER_TOKEN` | - | `/metrics` エンドポイントのBearerトークン |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | - | OTLPエクスポーター先のURL |

ローカル開発では、`mise exec` で実行すると `mise.toml` の `[env]`（`.env.example` を読み込む）からローカルの `docker compose` に合わせた値が設定される。

## 開発

環境一式（フロントエンド・バックエンド・mock IdP・DB・Redis）は、プロジェクトルートの `make dev/up` で起動する（ルートの `README.md` の「複数のworktreeで同時に動かす」を参照）。

バックエンドだけを手で起動する場合は、次のコマンドをすべて `mise exec` で実行する。`mise exec` を通すと、worktreeに割り当てたポートとDB・Redisの接続先が設定される（ADR-049）。通さないと、既定のポートで動いている別のworktreeのDBに接続する。

```bash
# DB・Redis・mock IdP（SSO用）を起動する（プロジェクトルートで実行）
mise exec -- docker compose up -d --wait postgres redis mock-idp

# DBマイグレーション
mise exec -- make migrate-up

# 開発サーバー起動。待ち受けポートは PORT で渡す
mise exec -- sh -c 'PORT=$BACKEND_PORT go run ./cmd/server/'
```

## その他のコマンド

```bash
# ビルド
make build

# テスト
make test

# Lint
make lint

# フォーマット
make fmt
```
