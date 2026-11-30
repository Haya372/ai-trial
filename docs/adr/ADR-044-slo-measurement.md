# ADR-044: SLOの定義と計測方式

- ステータス: 承認済

## コンテキスト

バックエンドはOpenTelemetry SDKでRED方式のメトリクス（`http_requests_total` / `http_errors_total` / `http_request_duration_seconds`）を収集し、`/metrics` でPrometheus形式に公開している（ADR-014）。`/metrics` はBearerトークン認証で保護されている（ADR-032）。

一方で、サービスが目指す信頼性の目標（SLO）がなく、メトリクスを蓄積・可視化する仕組みもない。そのため可用性やレイテンシが目標を満たしているか、目標に対してどれだけ余裕があるかを判断できない。

SLI・SLOを定義し、既存のメトリクスから達成状況とエラーバジェットの消費を追えるようにする。選択肢は次の観点で評価する。

- 既存のメトリクスとADR-014の方針（OpenTelemetry + Prometheus形式）のまま実現できるか
- ローカル環境で `docker compose up` だけで確認できるか
- 追加するツール・設定の保守コスト
- SLOの目標値が、現在のサービス規模で守れて、かつ劣化を検知できる水準か

## スコープ外

- アラート（burn rateアラートの通知先・ルール）の設計
- 本番環境のPrometheus・Grafanaの構築と運用
- フロントエンドのSLO
- エンドポイントごとに異なるSLOを設定すること

## 決定

### SLI・SLO

| SLO | SLI（良いイベントの比率） | 目標 |
|---|---|---|
| 可用性 | 5xx以外のレスポンス数 / 全レスポンス数 | 99.5% |
| レイテンシ | 300ms以内に返したリクエスト数 / 全リクエスト数 | 95% |

- 計測ウィンドウは30日ローリングとする
- 対象は `/health` と `/metrics` を除く全エンドポイントとする。この2つは監視用のアクセスで、ユーザーのリクエストではないため
- 4xxはクライアント起因のため可用性の失敗に数えない
- SLIの算出式・エラーバジェットの見方は [オブザーバビリティガイドライン](../guidelines/observability-guidelines.md#slo) に定義する

### 計測方式

- SLI・SLO達成率・エラーバジェット残量・バーンレートを、Prometheusのrecording ruleとして手書きで定義する（`observability/prometheus/rules/slo.yml`）
- Grafanaのダッシュボードをprovisioningで読み込み、recording ruleの結果を表示する（`observability/grafana/`）
- `docker-compose.yml` にPrometheusとGrafanaを追加する。ポートは `127.0.0.1` にだけ公開する
- Prometheusはホストで起動したバックエンド（`host.docker.internal:8080`）の `/metrics` をスクレイプする。Bearerトークンは環境変数 `METRICS_BEARER_TOKEN` からCompose secretとして渡し、`credentials_file` で読み込む。トークンをファイルとしてリポジトリに置かない
- Prometheusのデータ保持期間は、30日ウィンドウを計算できるよう35日とする
- 可用性SLI専用のカウンター `http_slo_responses_total`（ラベルは `class` = `5xx` / `other` のみ）を追加し、`/health`・`/metrics` を除いて数える。両方の系列をミドルウェアの初期化時に0で出力する。Prometheusの `increase()` は系列の最初のサンプルを増分として数えないため、`http_requests_total` のように最初の5xxで初めて現れる系列では、その1件が失敗として数えられないため
- `http_request_duration_seconds` のバケット境界を秒単位で明示し、レイテンシSLOのしきい値 `0.3` を含める。OpenTelemetryのデフォルト境界（0, 5, 10, 25, …）はミリ秒を想定しており、秒単位では大半のリクエストが1つのバケットに入り、300ms以内の比率を算出できないため

```mermaid
flowchart LR
  subgraph host[ホスト]
    backend["バックエンド<br/>go run ./cmd/server/<br/>:8080 /metrics"]
  end
  subgraph compose[docker compose]
    prometheus["Prometheus<br/>scrape + recording rule"]
    grafana["Grafana<br/>SLOダッシュボード"]
  end
  prometheus -- "Bearerトークン付きでスクレイプ" --> backend
  grafana -- "PromQL" --> prometheus
```

## 検討した選択肢

### 選択肢1: recording rule + Grafana（本決定）

#### 概要

SLO計算をPrometheusのrecording ruleとして手書きし、Grafanaのダッシュボードで表示する。

#### メリット

- 追加の生成ツールが不要で、PromQLを読めば計算内容が分かる
- SLI・達成率・エラーバジェット残量を一覧で確認できる
- ダッシュボードとデータソースをprovisioningでコード管理でき、`docker compose up` だけで再現できる

#### デメリット

- Grafanaのコンテナとダッシュボード定義（JSON）の保守が増える
- SLOを追加するときにrecording ruleを手で複製する必要がある

### 選択肢2: recording ruleのみ

#### 概要

recording ruleだけを定義し、PrometheusのWeb UIで `slo:*` のメトリクスを検索して確認する。

#### メリット

- 構成が最小で、保守するのはrecording ruleだけになる

#### デメリット

- 確認のたびにメトリクス名を入力する必要があり、達成状況を一目で把握できない

### 選択肢3: SLOルール生成ツール（Sloth・Pyrra等）

#### 概要

SLO定義のYAMLから、recording ruleとマルチウィンドウのburn rateアラートを生成する。

#### メリット

- SLOの追加がYAMLの数行で済み、アラートルールまで揃う

#### デメリット

- ツールが1つ増え、生成されたルールを読むにはツールの仕様の理解が必要になる
- SLOが2つでアラートもスコープ外の現状では、生成の恩恵が小さい

### SLOの目標値

| 案 | 可用性 | レイテンシ | 評価 |
|---|---|---|---|
| A（本決定） | 99.5%（30日で約3.6時間分のエラーを許容） | 95%が300ms以内 | 個人開発規模の運用で守れ、劣化は検知できる |
| B | 99.9%（30日で約43分） | 99%が500ms以内 | 24時間の運用体制がない現状では守れない |
| C | 99.0% | 90%が500ms以内 | 劣化してもSLO違反にならず、検知に使えない |

## 決定理由

**選択肢1を選ぶ理由**: 既存メトリクスとPrometheus形式のまま実現でき（ADR-014と整合）、`docker compose up` だけでSLOの状況を一覧できる。選択肢2は保守コストが最小だが確認の手間が大きい。選択肢3はSLOが少ない現状では、ツール追加のコストに見合わない。

**目標値に案Aを選ぶ理由**: 現在のサービス規模で守れ、かつ5xxの多発や応答の遅延が続けばエラーバジェットの消費として現れる水準のため。

## 結果

### 良い影響

- 可用性・レイテンシの達成状況とエラーバジェット残量を、ローカル環境で数値として確認できる
- SLOの定義がrecording ruleとしてコードに残り、変更履歴を追える

### 悪い影響

- `docker compose up` でPrometheusとGrafanaも起動するため、使用するリソースとポート（9090・3000）が増える。DBだけが必要な場合は `make db/up` を使う
- recording ruleとダッシュボードの式が、メトリクス名やラベルの変更に追従する必要がある。メトリクスを変更するときは `slo.yml` も合わせて更新する
- SLIはバックエンド自身が出力するメトリクスから算出するため、次のリクエストはSLIに反映されない。停止中の失敗を捉えるには外形監視が必要になる（本ADRのスコープ外とする本番環境の構築で扱う）
  - 最後のスクレイプから停止・クラッシュまでの間に処理したリクエスト（再起動でカウンターが0に戻る前の増分）
  - バックエンドが停止中・到達不能な間のリクエスト（接続が拒否され、メトリクス自体が生成されない。完全に停止していても可用性は下がらない）
