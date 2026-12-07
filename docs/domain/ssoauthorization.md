# SSOAuthorization ドメイン

## 概要

SSOでのログイン、またはパスワードを持たないユーザーの本人確認（[SPEC-014](../spec/SPEC-014-account-management.md)）を開始したときに作る、IdPへの認可リクエスト1件を表すドメイン。IdPから戻ったときに、そのリクエストが本サービスが発行したもので、同じブラウザから戻ってきたことを確かめるために使い、1回使ったら削除する。

## 用語定義

| 用語 | 説明 |
|---|---|
| SSOAuthorization | 認可リクエスト1件を表す集約ルート。stateハッシュ・IdP・code_verifier・nonce・用途・ユーザーID・有効期限を持つ |
| 用途 (purpose) | 認可リクエストの用途。`login`（SSOでのログイン・登録・連携。[SPEC-012](../spec/SPEC-012-sso-login.md)）または `reauth`（パスワードを持たないユーザーの本人確認。[SPEC-014](../spec/SPEC-014-account-management.md)） |
| ユーザーID (user_id) | 用途が `reauth` のときだけ持つ、認可リクエストを作成したセッションのユーザーID |
| state | 認可リクエストを識別する平文の値。IdPへの認可リクエストとブラウザのCookie `sso_state` にだけ載せ、DBには保存しない |
| stateハッシュ (state_hash) | state のSHA-256ハッシュ値（16進文字列）。DBにはこの値だけを保存する |
| code_verifier | PKCE（`S256`）で使う秘密の値。認可コードの交換時にIdPへ送る |
| nonce | IDトークンのリプレイを防ぐための値。IDトークンの `nonce` クレームと照合する |
| 有効期限 (expires_at) | 認可リクエストを使える期限。この時刻を含めてそれ以降は失効扱い |

## ビジネスルール

- state は `crypto/rand` による32バイトのランダム値をbase64url（パディングなし）でエンコードして生成する（[ADR-033](../adr/ADR-033-session-token-hashing.md) と同一パターン）
- IdPから戻ったときは、送られた state がCookie `sso_state` の値と一致し、そのハッシュに一致する有効な認可リクエストがあり、そのIdPが戻り先のIdPと一致する場合だけ受け付ける（ログインCSRFを防ぐため、[ADR-043](../adr/ADR-043-oidc-identity-provider-abstraction.md)）
- 有効期限は作成から10分とする（`expires_at = created_at + 10分`）。有効期限ちょうどの時刻は失効済みとして扱う
- 用途が `reauth` の認可リクエストは、パスワードを持たないユーザーのセッションでだけ作成できる。IdPから戻ったときは、送信したセッションのユーザーが作成時のユーザーIDと一致し、そのユーザーがまだパスワードを持たず、IDトークンのIdPアカウントがそのユーザーの連携と一致し、IDトークンの `auth_time` が認可リクエストの作成の1分前以降の場合だけ本人確認を成立させる（IdPがログインのやり直しを省略した場合に、資格情報なしで本人確認させないため）（[SPEC-014](../spec/SPEC-014-account-management.md)）
- 認可リクエストは1回使ったら削除する。同じ state での同時の送信は行ロックで直列化し、後続は使用済みとして扱う
- state・stateハッシュ・code_verifier・nonce をログ・トレースに出さない（[情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)）

## 不変条件

- `expires_at` は `created_at` より未来
- stateハッシュは全体で一意
- 用途が `reauth` のときはユーザーIDを持ち、`login` のときは持たない

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrSSOAuthorizationNotFound` | state のハッシュに一致する認可リクエストがない（未発行・使用済みのいずれか）、または state がCookieの値と一致しない |
| `ErrSSOAuthorizationExpired` | 一致する認可リクエストはあるが有効期限を過ぎている |
| `ErrSSOAuthorizationProviderMismatch` | 一致する認可リクエストはあるが、作成したIdPが戻り先のIdPと異なる（IdPの取り違えを防ぐため） |

## 関連ドキュメント

- [PRD-012: SSOログイン](../prd/PRD-012-sso-login.md)
- [SPEC-012: SSOログイン 仕様書](../spec/SPEC-012-sso-login.md)
- [PRD-013: アカウント管理](../prd/PRD-013-account-management.md)
- [SPEC-014: アカウント管理 仕様書](../spec/SPEC-014-account-management.md)
- [ADR-043: SSOのプロトコルとIdPの抽象化](../adr/ADR-043-oidc-identity-provider-abstraction.md)
- [ADR-033: セッショントークンの生成・保存方式](../adr/ADR-033-session-token-hashing.md)
