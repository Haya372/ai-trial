# ADR-043: SSOのプロトコルとIdPの抽象化

- ステータス: 承認済
- 関連Issue: #462
- 関連ADR: ADR-001（クリーンアーキテクチャ）, ADR-020（セッション管理方式）, ADR-033（セッショントークンの生成・保存方式）

## コンテキスト

外部のIDプロバイダー（以下、IdP）のアカウントでアカウント登録・ログインできるようにする（PRD-012、SPEC-012）。最初はmockのIdPだけに接続するが、対応するIdPは今後増える見込みがある。IdPを追加するたびに、アカウント作成・既存アカウントへの連携・ログインのユースケースを変更したくない。

IdPとのやり取りから本サービスが必要とするのは、次の4つの情報だけである。

- IdPでのアカウントID（アカウントの識別に使う）
- メールアドレス
- IdP側でメールアドレスが確認済みかどうか（確認済みのアカウントだけを受け付けるPRDの制約のため）
- 表示名

ログイン状態の管理は、IdPでの認証後もADR-020・ADR-033のDBセッションをそのまま使う。

選択肢は次の観点で評価する。

- 多くのIdPが対応していて、IdPごとの差分が小さいこと
- IdPで認証したユーザーの情報を、改ざんされていないと確認して受け取れること
- 認可コードの横取りとログインCSRFを防げること
- IdPを追加するとき、IdP固有の実装の追加だけで済むこと

## スコープ外

- 組織ごとに社内IdPを設定する企業向けSSO（PRD-012の非目標）
- IdPのアクセストークンを使った、IdPの他サービスとのデータ連携（PRD-012の非目標）
- mockのIdPの構成・起動方法（SPEC-012で定める）
- 期限切れになった認可リクエスト・連携待ちのレコードを削除する処理

## 決定

1. IdPとはOpenID Connect（OIDC）の認可コードフローでやり取りし、PKCE（`code_challenge_method=S256`）を必ず使う。要求するスコープは `openid email profile` とする
2. 認可リクエストごとに `state`・`nonce`・`code_verifier` を生成する。`state` はブラウザのHTTP-Only Cookieにも設定し、IdPから戻ったときにCookieの値と照合する。サーバーには `state` のSHA-256ハッシュと `nonce`・`code_verifier` を保存し、1回使ったら削除する
3. IDトークンは、IdPのJWKSによる署名、`iss`・`aud`・`exp` を検証し、`nonce` が保存した値と一致することを確認してから使う。IdPのUserInfoエンドポイントは使わず、必要な情報はIDトークンのクレーム（`sub`・`email`・`email_verified`・`name`）から取る
4. usecase層に、IdPごとの差分を吸収するポート `IdentityProvider` を定義する。ポートが持つ操作は次の2つだけとする
   - 認可エンドポイントのURLを組み立てる（入力: `state`・`nonce`・`code_verifier`）
   - 認可コードを交換し、IDトークンを検証して、IdPに依存しない形のクレーム（IdPでのアカウントID・メールアドレス・確認済みかどうか・表示名）を返す
5. アカウント作成・連携・ログインのユースケースは、IdPの識別子（`provider`）で `IdentityProvider` の実装を選び、ポートが返すクレームだけを使う。IdPごとの分岐をユースケースに書かない
6. infrastructure層に、OIDCに準拠したIdPに共通で使える実装を1つ置く。IdPごとの違いは、発行者（issuer）・クライアントID・クライアントシークレット・リダイレクトURIの設定で表す。標準のクレームに従わないIdPに対応するときは、そのIdP専用の `IdentityProvider` の実装を追加する
7. 実装には `golang.org/x/oauth2`（認可コードの交換・PKCE）と `github.com/coreos/go-oidc/v3`（ディスカバリ・JWKSの取得とキャッシュ・IDトークンの検証）を使う。`code_verifier` は `oauth2.GenerateVerifier` で生成し、`code_challenge` は `oauth2.S256ChallengeOption` で導出する（PKCEの値を自前で組み立てない）
8. IdPのディスカバリは、そのIdPを初めて使うときに行い、失敗したら次のリクエストで再試行する。IdPに接続できなくても、バックエンドの起動とSSO以外の機能は止めない
9. アカウントは、メールアドレスではなく `provider` と IDトークンの `sub` の組で識別する
10. IdPとの通信の打ち切りは次のとおりにする
    - `oidc.NewProvider` には、`oidc.ClientContext` で `Timeout` を設定した `http.Client` を渡す。ディスカバリと、`go-oidc` がJWKSを取得し直す処理は、このクライアントのタイムアウトで打ち切る（JWKSの取得はリクエストのコンテキストの期限では止まらないため。検証結果を参照）
    - 認可コードの交換は、`oauth2.HTTPClient` に同じクライアントを設定し、期限つきのリクエストのコンテキストで呼び出す
    - IdPごとの `oidc.Provider` は1つだけ作り、アプリケーション全体で共有する（JWKSのキャッシュを共有するため）

```mermaid
flowchart LR
    subgraph usecase
        UC[SSOのユースケース<br/>ログイン・登録・連携]
        Port[[IdentityProvider ポート]]
    end
    subgraph infrastructure
        OIDC[OIDC共通の実装<br/>x/oauth2 + go-oidc]
    end
    Cfg[(IdPごとの設定<br/>issuer・client_id・<br/>client_secret・redirect_uri)]
    IdP[IdP<br/>mock / 今後追加するIdP]

    UC --> Port
    OIDC -. 実装 .-> Port
    Cfg --> OIDC
    OIDC -->|ディスカバリ・トークン・JWKS| IdP
```

## 検討した選択肢

### 選択肢1: OIDC 認可コードフロー + PKCE（本決定）

#### 概要

IdPから認可コードを受け取り、サーバーがトークンエンドポイントで交換して、署名付きのIDトークンからユーザーの情報を得る。

#### メリット

- 主要なIdPの多くが対応しており、ディスカバリで各エンドポイントを取得できるため、IdPごとの差分が設定値だけで済むことが多い
- 確認済みかどうかを含むメールアドレスが標準のクレーム（`email`・`email_verified`）で定義されており、IdPごとのAPIを呼ばずに受け取れる
- IDトークンは署名されており、`nonce` の照合でリプレイを防げる。PKCEで認可コードの横取りを、Cookieに結び付けた `state` でログインCSRFを防げる

#### デメリット

- 署名検証・JWKSのキャッシュ・ディスカバリなど、実装する要素が多い（ライブラリで補う）
- 標準のクレームに従わないIdPには、専用の実装が必要になる

### 選択肢2: OAuth 2.0 認可コードフロー + IdPごとのユーザー情報API

#### 概要

OAuth 2.0でアクセストークンを取得し、IdPごとのユーザー情報APIでメールアドレスなどを取得する。

#### メリット

- OIDCに対応していないIdPも同じ方式で扱える

#### デメリット

- ユーザー情報APIの形式・メールアドレスの確認状態の表し方がIdPごとに異なり、IdPを追加するたびに取得と変換の実装が必要になる
- 署名付きのIDトークンがないため、受け取った情報が誰向けに発行されたかを検証できない

### 選択肢3: SAML 2.0

#### 概要

IdPが発行する署名付きのXMLアサーションで認証結果を受け取る。

#### メリット

- 企業向けのIdPで広く使われている

#### デメリット

- 個人向けのIdPの対応が少ない。企業向けSSOはPRD-012の非目標である
- XML署名の検証など実装と運用の負担が大きい

## 決定理由

- IdPごとの差分の小ささ: OIDCはディスカバリと標準のクレームにより、IdPの追加が設定値の追加で済むことが多い。選択肢2はIdPごとにユーザー情報の取得と変換が必要になる
- 改ざんされていないことの確認: 選択肢1はIDトークンの署名・`aud`・`nonce` を検証できる。選択肢2にはこれに当たる仕組みがない
- 認可コードの横取りとログインCSRFへの対策: PKCEとCookieに結び付けた `state` で対策できる。サーバーで認可コードを交換する構成でもPKCEを併用し、クライアントシークレットが漏洩した場合の横取りも防ぐ
- IdP追加時の変更範囲: ユースケースが依存するのは `IdentityProvider` ポートとIdPに依存しないクレームだけである。IdPの追加は、設定の追加か、そのIdP専用の実装の追加で済む
- ライブラリ: `golang.org/x/oauth2` はGoプロジェクトが管理する `golang.org/x` 配下のモジュールで、PKCE用の関数（`GenerateVerifier`・`S256ChallengeOption`・`VerifierOption`）を持つ。`go-oidc` はJWKSをキャッシュし、IDトークンの `kid` がキャッシュにない場合だけJWKSを取得し直すため、IdPの鍵の更新に追従しながら、ログインのたびにJWKSを取得せずに済む

## 検証結果

- `golang.org/x/oauth2` v0.36.0 のソース（`pkce.go`）に `GenerateVerifier`・`VerifierOption`・`S256ChallengeOption` があることを確認した
- `github.com/coreos/go-oidc/v3` v3.11.0 のソースで、次を確認した
  - `NewProvider` がディスカバリを行うこと
  - `IDTokenVerifier.Verify` が署名・`iss`・`aud`・`exp` を検証すること
  - `RemoteKeySet` が鍵をキャッシュし、`kid` が一致しない場合だけJWKSを取得し直すこと
- `RemoteKeySet` は、作成時のコンテキストを `context.WithoutCancel` で保持し（`oidc/jwks.go` の `newRemoteKeySet`）、JWKSの取得をバックグラウンドの goroutine で実行する（`keysFromRemote`）。呼び出し元はコンテキストの期限で戻るが、取得そのものは止まらず、取得中の状態（`inflight`）が残る間は、`kid` がキャッシュにない以後の検証がすべて同じ取得を待つ。`Provider` が作る `RemoteKeySet` は `context.Background()` に `NewProvider` で渡した HTTP クライアントだけを載せたものであり（`oidc/oidc.go` の `remoteKeySet`）、JWKSの取得を打ち切れるのは、このクライアントのタイムアウトだけである（決定10）
- `nonce` は `Verify` では照合されないため、返されたIDトークンの `Nonce` と保存した値をアプリケーションで照合する（決定3）

## 結果

### 良い影響

- IdPを追加するとき、アカウント作成・連携・ログインのユースケースを変更しなくて済む
- mockのIdPも実在のIdPと同じOIDCの経路で接続するため、ローカル開発とE2Eテストで本番と同じコードを通せる
- IdP側でメールアドレスが変わっても、`sub` で識別するため同じアカウントにログインできる

### 悪い影響

- `golang.org/x/oauth2` と `go-oidc`（と、その依存の `go-jose`）が新しく依存に加わる。対処: 使う範囲をinfrastructure層のOIDC共通の実装の中に閉じ、ほかの層からは参照しない。脆弱性はADR-040の依存関係スキャンの対象として扱う
- OIDCの標準のクレームに従わないIdPには、専用の実装が必要になる。対処: 決定6のとおり、そのIdP専用の `IdentityProvider` の実装を追加し、ユースケースは変更しない
- 認可リクエストをDBに保存するため、ログイン開始のたびに1行書き込みが発生し、期限切れの行が残る。対処: 期限切れの行を削除する処理は別Issueで扱う。それまでは、認可リクエストの作成を同一IPアドレスあたりの回数で制限し（SPEC-012）、行が増える速さを抑える。複数のIPアドレスから大量に作成された場合は行が増え続けるため、削除する処理の優先度を上げる
