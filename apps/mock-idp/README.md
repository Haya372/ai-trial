# mock-idp

SSOログイン（SPEC-012）をローカル開発とE2Eテストで動かすための、OpenID ConnectのmockのIdP。
ログイン画面に入力した任意のメールアドレスでIDトークンを発行するため、本番環境では使わない（デプロイ先・本番の設定に含めない）。

## 起動

```bash
# docker compose で起動（プロジェクトルートで実行。make dev/up でも起動する）
mise exec -- docker compose up -d mock-idp

# またはこのディレクトリで直接起動
go run .
```

docker compose では、ホストに公開するポートと発行者を `MOCK_IDP_PORT`、受け付けるリダイレクトURIを `WEB_PORT` から決める。`mise exec` を通すと、worktreeに割り当てたポートを使う（ADR-049）。

E2Eテストでは、起動済みのmock IdPがなければ Playwright の `webServer`（`apps/e2e/playwright.config.ts`）が起動する。

## 設定

| 環境変数 | 既定値 | 内容 |
|---|---|---|
| `LISTEN_HOST` | `127.0.0.1` | 待ち受けるアドレス。docker compose では `0.0.0.0`（ホスト側は `127.0.0.1` だけに公開） |
| `PORT` | `9400` | 待ち受けるポート |
| `ISSUER` | `http://localhost:<PORT>` | 発行者（`iss`）。ブラウザとバックエンドの両方がこのURLで到達できる値にする |
| `CLIENT_ID` | `ai-trial` | 受け付けるクライアントID |
| `CLIENT_SECRET` | `mock-idp-secret` | 受け付けるクライアントシークレット |
| `REDIRECT_URIS` | `http://localhost:5173/sso/callback,http://localhost:4173/sso/callback` | 受け付けるリダイレクトURI（カンマ区切り） |

## ログイン画面の入力とIDトークン

| 入力 | IDトークン |
|---|---|
| メールアドレス | `email` はそのまま、`sub` は小文字にした値の SHA-256（16進文字列） |
| 表示名 | `name`。空欄のときは `name` を含めない |
| 「メールアドレス確認済み」 | `email_verified` |
| 「ログイン」ボタンを押した時刻 | `auth_time` |

ログイン済みの状態を持たず、毎回ログイン画面を表示する。そのため `prompt=login`・`max_age` を指定した認可リクエスト（SPEC-014 の本人確認）でも、動作は変わらない。

メールアドレスの形式は確認しない（バックエンドの形式チェックをE2Eテストで確かめるため）。
署名鍵は起動のたびに生成するため、再起動前に発行したIDトークンは検証できなくなる。

## テスト・Lint

```bash
go test ./...
mise exec -- golangci-lint run ./...
```
