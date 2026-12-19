# ADR-049: worktreeごとのポートの割り当てとDB・Redisのデータの分離

- ステータス: 承認済
- 関連Issue: #628, #652
- 関連ADR: ADR-045（IPレート制限のRedis）, ADR-048（複数のworktreeで並列に動作確認する実行環境の方式）

## コンテキスト

ADR-048で、複数のworktreeで並列に動作確認する方式として「ホスト上で、worktreeごとに異なるポートを使う」（方式B）を採用した。ポートは環境変数（`WEB_PORT` など）で指定できるが、値は2つ目以降のworktreeで手で設定する必要がある。ADR-048は、worktreeごとに値を自動で割り当てる方法を、環境一式を起動するコマンドで決めるとしていた。

あわせて、DBとRedisの接続先が全worktreeで共通になっている。PostgreSQLとRedisは `docker-compose.yml` で起動し、ホストの固定のポート（5432・6379）へ公開している。1つのworktreeで起動すると、他のworktreeのバックエンド・マイグレーション・E2Eテストも同じDB・Redisへ接続するため、次のことが互いに影響する。

- マイグレーションの適用状況と、登録したデータ
- IPレート制限の回数（ADR-045でRedisに保存している）

バックエンドの統合テストはtestcontainersでテストごとにDB・Redisを起動するため、この影響を受けない。

環境変数はmise（`mise.toml` の `[env]`）経由で渡す。miseは `[env]` の `_.file` に書いたファイルの値で、シェルで設定した同名の環境変数を上書きする。後に書いたファイルの値は、先に書いたファイルの値を上書きする。

選択肢は次の観点で評価する。

- 一方のworktreeで行ったデータの登録・マイグレーションが、もう一方に影響しないこと
- 2つ目以降のworktreeで、ポートを手で選んで設定する手間がないこと
- マイグレーション・E2Eテストなど、起動コマンド以外のmise経由のコマンドも、同じworktreeのポートとデータを使うこと

## スコープ外

- 実行環境の方式（ADR-048で決定済み）
- Claude Codeのサンドボックスで、ポートの待ち受けとDockerの利用を許可する設定（設定の変更はユーザーが判断する）
- Playwright MCPのブラウザのプロファイル・Cookieの分離（#628）
- OpenTelemetry Collector・Prometheus・Grafanaのworktreeごとの分離。動作確認に必須ではないため、ポートは固定のままにする

## 決定

1. worktreeごとに、DB・Redisを別々のコンテナで起動する。`docker compose` はプロジェクト名の既定値をディレクトリ名にするため、worktreeごとに別のプロジェクトになり、コンテナとボリューム（データ）も分かれる。ホストへ公開するポートは `DB_PORT`・`REDIS_PORT` でworktreeごとに変える
2. worktreeごとに番号（0〜9）を割り当て、各ポートを「既定値 + 番号 × 100」にする。対象のポートはADR-048の6つに `DB_PORT`・`REDIS_PORT` を加えた8つとする

   | 環境変数 | 番号0（既定値） | 番号1 |
   |---|---|---|
   | `WEB_PORT` | `5173` | `5273` |
   | `BACKEND_PORT` | `8080` | `8180` |
   | `MOCK_IDP_PORT` | `9400` | `9500` |
   | `E2E_WEB_PORT` | `4173` | `4273` |
   | `E2E_BACKEND_PORT` | `8081` | `8181` |
   | `E2E_MOCK_IDP_PORT` | `9401` | `9501` |
   | `DB_PORT` | `5432` | `5532` |
   | `REDIS_PORT` | `6379` | `6479` |

   - メインのworktree（`git worktree list` の先頭）は番号0にする。今までと同じポートとデータを使い続けられる
   - それ以外のworktreeは、他のworktreeが使っていない番号のうち、1以上の最小のものにする
   - 番号の上限は9にする。番号10では `E2E_WEB_PORT`（4173 + 1000）が番号0の `WEB_PORT`（5173）と重なるため
3. 割り当てた番号とポートは、worktreeの `.dev-env/ports.env` に保存する（gitの管理対象外）。番号は `scripts/dev-env.sh` が割り当て、一度保存した番号は変えない。他のworktreeが使っている番号は、各worktreeの `.dev-env/ports.env` から読む
4. `mise.toml` の `_.file` で、`.env.example` の後に `.dev-env/ports.env` を読み込む。ポートの値の優先順位は「`.dev-env/ports.env` > シェルの環境変数 > 既定値」になる。これにより、`make migrate-up` やE2Eテストなど、mise経由のすべてのコマンドが同じworktreeのポートとDB・Redisを使う。ポートを変えたい場合は `.dev-env/ports.env` を編集する
5. 環境一式の起動・停止は `scripts/dev-env.sh`（`make dev/up`・`make dev/down`）で行う

   | サブコマンド | 内容 |
   |---|---|
   | `ports` | 番号とポートを割り当て（割り当て済みならそのまま）、出力する |
   | `up` | PostgreSQL・Redis・mock IdPを `docker compose` で起動し、マイグレーションを適用してから、バックエンドとフロントエンドをバックグラウンドで起動する |
   | `down` | バックエンドとフロントエンドを止め、`docker compose` のコンテナを止める。データは残す |
   | `status` | ポートと、各サーバーの状態を出力する |

   - `up` は、バックエンドとフロントエンドのポートが使用中ならエラーで止める（ADR-048 決定5）。起動後にヘルスチェックで応答を確かめ、プロセスが終了した場合はログを出してエラーで止める
   - バックエンドとフロントエンドのPIDとログは `.dev-env/` に置く

```mermaid
flowchart LR
    subgraph wtA["worktree A（番号0）"]
        webA["フロントエンド :5173"] -- "/api" --> beA["バックエンド :8080"]
        beA --> idpA["mock IdP :9400"]
        beA --> pgA[("PostgreSQL :5432<br/>プロジェクトA のボリューム")]
        beA --> rdA[("Redis :6379")]
    end
    subgraph wtB["worktree B（番号1）"]
        webB["フロントエンド :5273"] -- "/api" --> beB["バックエンド :8180"]
        beB --> idpB["mock IdP :9500"]
        beB --> pgB[("PostgreSQL :5532<br/>プロジェクトB のボリューム")]
        beB --> rdB[("Redis :6479")]
    end
```

## 検討した選択肢

### 選択肢1: worktreeごとに別のコンテナで起動し、番号でポートを割り当てる（採用）

#### 概要

決定のとおり。DB・Redisのコンテナをworktreeごとに起動し、worktreeの番号からすべてのポートを決める。

#### メリット

- マイグレーション・データ・IPレート制限の回数が、コンテナごと分かれる
- 番号を1つ決めればすべてのポートが決まり、他のworktreeと重ならない
- `docker-compose.yml` を変えずに済む

#### デメリット

- worktreeの数だけPostgreSQLとRedisのコンテナが動き、メモリを使う
- 同時に使えるworktreeは10個まで

### 選択肢2: 1つのコンテナを共有し、worktreeごとにDB名・Redisの論理DBを分ける

#### 概要

PostgreSQLとRedisは1つずつ起動し、worktreeごとに別のデータベース（`ai_trial_dev_<worktree名>`）と、Redisの論理DB番号（0〜15）を使う。

#### メリット

- コンテナが増えず、メモリを使わない

#### デメリット

- `DB_NAME` は `.env.example` に書かれており、miseがシェルの値を上書きするため、worktreeごとに変えるには `.env.example` の構成も変える必要がある
- worktreeごとのデータベースを作る処理（`scripts/init-db.sh` は初回起動時しか実行されない）と、不要になったデータベースを消す手順が別途必要になる
- PostgreSQLのバージョンや拡張の変更を試すと、他のworktreeにも影響する

### 選択肢3: ポートを割り当てるファイルを作らず、シェルで環境変数を設定する

#### 概要

ADR-048のとおり、2つ目以降のworktreeではシェルで各ポートを `export` してからコマンドを実行する。

#### メリット

- 新しいファイルや仕組みが要らない

#### デメリット

- worktreeごとに、他と重ならない8つのポートを手で選ぶ必要がある
- 設定を忘れたターミナルでマイグレーションやE2Eテストを実行すると、気づかずに別のworktreeのDBへ接続する

## 決定理由

- データの分離の観点で、選択肢1はコンテナごと分かれるため、マイグレーション・データ・IPレート制限の回数のいずれも確実に分かれる。選択肢2も分けられるが、データベースの作成・削除の手順と `.env.example` の構成変更が必要になる
- 手間の観点で、選択肢1と2は番号を自動で割り当てるため、ポートを手で選ばずに済む。選択肢3は手で選ぶ必要がある
- mise経由のコマンドの観点で、選択肢1は `.dev-env/ports.env` をmiseが読み込むため、起動コマンド以外のコマンドも同じworktreeのポートを使う。選択肢3は、ターミナルごとに設定を忘れない必要がある

## 結果

### 良い影響

- `make dev/up` だけで、他のworktreeと重ならないポートとデータで環境一式を起動できる
- マイグレーション・E2Eテストなどmise経由のコマンドも、自動で同じworktreeのDB・Redisを使う
- メインのworktreeは今までと同じポートとデータを使い続けられる

### 悪い影響

- `.dev-env/ports.env` があるworktreeでは、シェルで設定したポートがmiseに上書きされる。ADR-048の手順（シェルで `export`）からは変わるため、ルートの `README.md` の手順を `.dev-env/ports.env` の編集に書き換える
- 削除したworktreeの番号は、そのディレクトリがなくなれば再利用される。ディレクトリを残したまま使わなくなったworktreeは番号を使い続けるため、番号が足りなくなった場合はそのworktreeの `.dev-env/ports.env` を削除する
- miseを通さずに `docker compose` を実行すると、既定のポート（番号0）で起動する。ルートの `Makefile` の `db/up` はmise経由で起動する
