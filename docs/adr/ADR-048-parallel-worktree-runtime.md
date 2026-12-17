# ADR-048: 複数のworktreeで並列に動作確認する実行環境の方式

- ステータス: 承認済
- 関連Issue: #628, #651
- 関連ADR: ADR-034（E2Eテストフレームワークと実行構成）, ADR-043（SSOのプロトコルとIdPの抽象化）

## コンテキスト

複数のgit worktreeで並列に開発し、それぞれの変更を実際に動かして確認したい。ローカルで動かすサーバーは次の4つで、互いの接続先はポート番号で決まる。

| サーバー | 起動方法 | 接続先 |
|---|---|---|
| フロントエンド（Vite） | 開発時は `vite`、E2Eテストでは `vite preview` | `/api` をバックエンドへプロキシする |
| バックエンド | `go run ./cmd/server`。E2Eテストではビルドしたバイナリ | 認可リクエストのリダイレクト先（フロントエンド）、mock IdPの発行者URL |
| mock IdP（SPEC-012のSSO用） | `docker compose` または `go run .`。E2Eテストでは `go run .` | 受け付けるリダイレクト先（フロントエンド） |
| E2Eテスト（Playwright） | `playwright test` | 上の3つを `webServer` で起動し、ブラウザでフロントエンドを開く |

ポートと接続先が固定されていると、2つ目のworktreeでサーバーを起動したときに、別のworktreeのサーバーへ気づかず接続してしまう。

- Viteは既定のポートが使用中だと、エラーにせず別のポートで起動する。プロキシ先のバックエンドは固定のため、画面は自分のworktree、APIは別のworktreeという状態でも動いてしまう
- Playwrightはローカルでは起動済みのサーバーを使い回す設定（`reuseExistingServer`）のため、別のworktreeのサーバーに対してテストが通ってしまう
- mock IdPは、ポートと受け付けるリダイレクト先が固定のため、2つのworktreeで同時にSSOログインできない

環境変数は mise（`mise.toml` の `[env]`）経由で渡すことが多い。miseは `.env.example` に書かれた値で、シェルで設定した同名の環境変数を上書きする。一方、`mise.toml` に `get_env` で書いた値はシェルの環境変数に従う（本ADRの作成時に `mise exec` で確認した）。

実行環境の方式として、次の2つを比較する。

- B. ホスト上で、worktreeごとに異なるポート・DB・Redisを使う
- C. worktreeごとに、DBを含む環境一式をコンテナで起動して隔離する

選択肢は次の観点で評価する。

- 別のworktreeのサーバーに接続したまま、気づかずに確認してしまうことがないこと
- 変更の規模と、日々の開発で増える手間
- 将来、コンテナでの隔離へ移るときに、変更を作り直さずに済むこと

## スコープ外

- worktreeごとのDB・Redisのデータの分け方と、環境一式を起動・停止するコマンド（#652。本ADRの方式Bに従って決める）
- Claude Codeのサンドボックスで、ポートの待ち受けを許可する設定（設定の変更はユーザーが判断する）
- Playwright MCPのブラウザのプロファイル・Cookieの分離（#628）

## 決定

1. 方式Bを採用する。ホスト上で、worktreeごとに異なるポートを使ってサーバーを起動する。方式Cは採用しないが、ポートと接続先をすべて環境変数で受け取る形にしておき、コンテナで起動する場合もそのまま使えるようにする
2. ポートは次の環境変数で指定する。開発用とE2Eテスト用を分け、同じworktreeで開発サーバーを動かしたままE2Eテストを実行できるようにする

   | 環境変数 | 既定値 | 使う場所 |
   |---|---|---|
   | `WEB_PORT` | `5173` | 開発用のフロントエンド |
   | `BACKEND_PORT` | `8080` | 開発用のバックエンド（Viteのプロキシ先） |
   | `MOCK_IDP_PORT` | `9400` | 開発用のmock IdP |
   | `E2E_WEB_PORT` | `4173` | E2Eテストのフロントエンド |
   | `E2E_BACKEND_PORT` | `8081` | E2Eテストのバックエンド |
   | `E2E_MOCK_IDP_PORT` | `9401` | E2Eテストのmock IdP |

   1つ目のworktreeは既定値のまま使う。2つ目以降のworktreeでは、他のworktreeと重ならない値を、サーバーを起動するときにシェルで設定する。開発サーバーには開発用の3つ、E2Eテストには `E2E_` で始まる3つを設定する。両方を動かす場合は6つとも設定する（例: `WEB_PORT=5273 BACKEND_PORT=8180 MOCK_IDP_PORT=9500 E2E_WEB_PORT=4273 E2E_BACKEND_PORT=8181 E2E_MOCK_IDP_PORT=9501`）。worktreeごとに値を自動で割り当てる方法は、#652の起動コマンドで決める

3. ポートから決まる接続先（バックエンドの `WEB_APP_ORIGIN`・`SSO_MOCK_ISSUER`・`SSO_MOCK_REDIRECT_URI`）は、`.env.example` に書かず、`mise.toml` の `[env]` でポートの環境変数から組み立てる。ポートの環境変数も `.env.example` に書かず、`mise.toml` で `get_env` の既定値として書く。これにより、シェルで設定したポートがmiseに上書きされない
4. サーバー自体の設定項目（バックエンドの `PORT`、mock IdPの `PORT`・`ISSUER`・`REDIRECT_URIS`）は変えない。上の環境変数からこれらへ値を渡すのは、起動する側（Viteの設定、Playwrightの設定、`docker-compose.yml`、#652の起動コマンド）が行う
5. 指定したポートが使用中の場合は、エラーで止める。別のポートへの切り替えと、起動済みのサーバーの使い回しはしない
   - Viteは、`server.strictPort` を有効にする。プレビュー（`vite preview`）の `preview.strictPort` は、この値を引き継ぐ
   - Playwrightの `webServer` は、ローカルでも `reuseExistingServer` を無効にする。Playwrightは、起動前にURLへ接続できるとエラーで止まる
   - バックエンドとmock IdPは、ポートが使用中だと待ち受けに失敗して終了する（現在の挙動のまま）
   - `docker compose` で起動するmock IdPは、公開するポートが使用中だとDockerが起動に失敗する

```mermaid
flowchart LR
    subgraph wt1["worktree A（既定のポート）"]
        webA["フロントエンド<br/>WEB_PORT=5173"] -- "/api" --> beA["バックエンド<br/>BACKEND_PORT=8080"]
        webA -. "SSO" .-> idpA["mock IdP<br/>MOCK_IDP_PORT=9400"]
        beA --> idpA
    end
    subgraph wt2["worktree B（環境変数で変更）"]
        webB["フロントエンド<br/>WEB_PORT=5273"] -- "/api" --> beB["バックエンド<br/>BACKEND_PORT=8180"]
        webB -. "SSO" .-> idpB["mock IdP<br/>MOCK_IDP_PORT=9500"]
        beB --> idpB
    end
```

## 検討した選択肢

### 選択肢B: worktreeごとにポートとDBを割り当てる（採用）

#### 概要

ホスト上で、worktreeごとに異なるポートでサーバーを起動する。ポートと接続先は環境変数で受け取り、ポートが使用中ならエラーで止める。

#### メリット

- 変更が、各サーバーの起動設定と `mise.toml`・`docker-compose.yml` で済む
- ホストで開発する今の手順（`go run`・`vite`・`playwright test`）がそのまま使える

#### デメリット

- worktreeごとに、他と重ならないポートを選ぶ必要がある
- Claude Codeからサーバーを起動するには、サンドボックスでポートの待ち受けを許可する必要がある

### 選択肢C: worktreeごとにコンテナで隔離する

#### 概要

worktreeごとに、DB・Redis・バックエンド・フロントエンド・mock IdPの一式をコンテナで起動する。

#### メリット

- ポートとデータの分離が最も確実
- コンテナ内のポートは固定のままでよい

#### デメリット

- 全サーバーのコンテナ定義と、ホストへ公開するポートの割り当てが必要で、構築の規模が大きい
- ホストのブラウザ（Playwright MCP）から確認するには、結局ホスト側のポートを重ならないよう割り当てる必要がある

## 決定理由

- 気づかずに別のworktreeへ接続しない観点では、どちらの方式もポートが使用中ならエラーで止める仕組みが必要で、差はない。Bでも、Viteの `strictPort` とPlaywrightの `reuseExistingServer` 無効化で満たせる
- 変更の規模の観点で、Bは起動設定の変更で済む。Cは全サーバーのコンテナ定義が必要になる
- 将来の移行の観点で、ポートと接続先を環境変数で受け取る変更はCでも必要になる。Bで先に入れておけば、Cへ移るときに作り直さずに済む

## 結果

### 良い影響

- 環境変数でポートを変えるだけで、複数のworktreeの環境を同時に動かせる
- ポートが重なった場合はエラーで止まるため、別のworktreeのサーバーで確認したまま気づかない状態がなくなる
- 開発サーバーを動かしたまま、同じworktreeでE2Eテストを実行できる

### 悪い影響

- ローカルでもE2Eテストのたびにサーバーを起動するため、起動済みのサーバーを使い回していたときより時間がかかる。別のworktreeのサーバーで誤ってテストが通るのを防ぐ方を優先する
- 2つ目以降のworktreeでは、6つのポートを手で設定する必要がある。#652の起動コマンドでworktreeごとに割り当てる
- 環境変数を `mise.toml` で組み立てるため、miseを通さずに起動すると既定値になる。バックエンドとmock IdPを直接起動する場合は、`PORT` などを自分で渡す
