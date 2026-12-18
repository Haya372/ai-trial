# システム構成

システムを構成するコンポーネントと通信経路。
デプロイ先のインフラは未確定のため、環境に依存しない論理構成を示す。

## 構成図

```mermaid
flowchart LR
    subgraph browser["ブラウザ"]
        web["apps/web<br/>SPA"]
    end

    static["静的ファイル配信"]

    subgraph app["サーバー"]
        backend["apps/backend<br/>API"]
        worker["EmailSenderWorker<br/>（apps/backend 内）"]
    end

    subgraph data["データストア"]
        postgres[("PostgreSQL")]
        redis[("Redis")]
    end

    subgraph external["外部サービス"]
        idp["OIDC IdP"]
        mail["メール送信サービス<br/>（未確定）"]
    end

    subgraph observability["オブザーバビリティ"]
        otel["OpenTelemetry Collector"]
        prometheus["Prometheus"]
        grafana["Grafana"]
    end

    web -->|"ビルド成果物の取得"| static
    web -->|"API呼び出し"| backend
    web -->|"SSOログイン（リダイレクト）"| idp
    backend -->|"トークン取得・IDトークン検証"| idp
    backend -->|"業務データ・セッション・メール送信履歴"| postgres
    backend -->|"IPアドレス単位の回数制限"| redis
    worker -->|"未送信メールの取得・送信結果の更新"| postgres
    worker -.->|"メール送信"| mail
    backend -->|"トレース（OTLP）"| otel
    prometheus -->|"/metrics をBearerトークン付きで収集"| backend
    grafana -->|"クエリ"| prometheus
```

点線の経路は未実装（#465）。

## コンポーネント

| コンポーネント | 役割 | 関連ADR |
|---|---|---|
| `apps/web` | フロントエンド（React のSPA）。ビルド成果物を静的ファイルとして配信し、ブラウザ上で動く | [ADR-005](../adr/ADR-005-frontend-framework.md), [ADR-006](../adr/ADR-006-frontend-build-tool.md), [ADR-016](../adr/ADR-016-schema-driven-development.md) |
| `apps/backend` | バックエンドAPI（Go） | [ADR-001](../adr/ADR-001-clean-architecture.md), [ADR-003](../adr/ADR-003-backend-language.md), [ADR-004](../adr/ADR-004-backend-web-framework.md), [ADR-022](../adr/ADR-022-cqrs.md) |
| EmailSenderWorker | `apps/backend` 内で動き、DBに書かれたメール送信履歴（アウトボックス）を取り出して送信する。`EMAIL_SENDER_WORKER_ENABLED=true` のときだけ起動する | [ADR-038](../adr/ADR-038-email-async-outbox.md), [ADR-039](../adr/ADR-039-email-template-params-storage.md) |
| PostgreSQL | 業務データ・セッション・メール送信履歴を保存する | [ADR-008](../adr/ADR-008-backend-database.md), [ADR-020](../adr/ADR-020-session-management.md), [ADR-033](../adr/ADR-033-session-token-hashing.md) |
| Redis | IPアドレス単位の回数制限のカウンタを保持する | [ADR-045](../adr/ADR-045-ip-rate-limit-redis.md) |
| OIDC IdP | SSOログインの認証を行う外部のIdP | [ADR-043](../adr/ADR-043-oidc-identity-provider-abstraction.md) |
| メール送信サービス | メールを配送する外部サービス | [ADR-038](../adr/ADR-038-email-async-outbox.md) |
| OpenTelemetry Collector | バックエンドのトレースを受け取る | [ADR-014](../adr/ADR-014-observability-policy.md) |
| Prometheus | バックエンドの `/metrics` を収集し、SLOのルールを評価する | [ADR-032](../adr/ADR-032-metrics-endpoint-bearer-auth.md), [ADR-044](../adr/ADR-044-slo-measurement.md) |
| Grafana | Prometheus のメトリクスをダッシュボードで表示する | [ADR-044](../adr/ADR-044-slo-measurement.md) |

## ローカル開発環境

`apps/backend` と `apps/web` はホスト上で起動し、データストア・オブザーバビリティは `docker-compose.yml` で起動する。本番と異なる点は次のとおり。

| 項目 | ローカル開発環境 |
|---|---|
| ブラウザからのAPI呼び出し | `apps/web` の Vite 開発サーバーが `/api` を `apps/backend` へプロキシする |
| OIDC IdP | `apps/mock-idp`（任意のメールアドレスでIDトークンを発行するmock） |
| OpenTelemetry Collector | 受け取ったトレースを `debug` exporter に出力する |

E2Eテスト（`apps/e2e`、[ADR-034](../adr/ADR-034-e2e-test-framework.md)）は Playwright の `webServer` で `apps/backend`・`apps/web`・`apps/mock-idp` を起動する。
