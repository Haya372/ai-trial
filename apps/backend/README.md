# backend

バックエンドAPIサーバー（Go）。

## 環境変数

| 変数名 | 必須 | 説明 |
|---|---|---|
| `DATABASE_URL` | ✓ | PostgreSQL接続URL（`postgresql://` 形式） |
| `REDIS_URL` | ✓ | Redis接続URL（`redis://` 形式） |
| `WEB_APP_ORIGIN` | ✓ | フロントエンドのオリジン（`https://example.com` 形式） |
| `TRUSTED_PROXIES` | - | 信頼するプロキシのCIDR、カンマ区切り（例: `10.0.0.0/8,192.168.0.1`）。未設定時はプロキシなし |
| `PORT` | - | リッスンポート（デフォルト: `8080`） |
| `METRICS_BEARER_TOKEN` | - | `/metrics` エンドポイントのBearerトークン |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | - | OTLPエクスポーター先のURL |

ローカル開発では、`mise exec` で実行すると `mise.toml` の `[env]`（`.env.example` を読み込む）からローカルの `docker compose` に合わせた値が設定される。

## 開発

```bash
# DB・Redis起動（プロジェクトルートで実行）
docker compose up -d

# DBマイグレーション
make migrate-up

# 開発サーバー起動
go run ./cmd/server/
```

別のworktreeと同時に動かすときは、ポートの環境変数（ADR-048）を設定し、`PORT` に `BACKEND_PORT` と同じ値を渡して起動する。
バックエンドが使うフロントエンドとmock IdPのURLは `WEB_PORT`・`MOCK_IDP_PORT` から決まるため、`BACKEND_PORT` だけでなく3つとも設定する。設定しないと、既定のポートで動いている別のworktreeのフロントエンドとmock IdPを指す。

```bash
WEB_PORT=5273 BACKEND_PORT=8180 MOCK_IDP_PORT=9500 mise exec -- sh -c 'PORT=$BACKEND_PORT go run ./cmd/server/'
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
