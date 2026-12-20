# TwoFactorChallenge ドメイン

## 概要

メールアドレス + パスワードでのログインの1段階目を済ませたユーザーが、2段階目（認証アプリのコード・リカバリーコード）を送るまでの待ちの状態1件を表すドメイン。1段階目を成功させた時点で発行し、トークンをHTTP-Only Cookie（`two_factor`）で持たせる。2段階目に成功したら消費する。5分で失効する。

## 用語定義

| 用語 | 説明 |
|---|---|
| TwoFactorChallenge | 2段階目の待ちの状態1件を表す集約ルート。`TokenHash`・`UserID`・`ExpiresAt`・`CreatedAt` を持つ。`User` 集約とは別集約 |
| トークン (token) | 2段階目を特定する平文の値。発行時に一度だけ払い出し、HTTP-Only Cookie（`two_factor`）にだけ載せ、DBには保存しない |
| トークンハッシュ (token_hash) | トークンのSHA-256ハッシュ値（16進文字列）。DBにはこの値のみを保存する（[ADR-033](../adr/ADR-033-session-token-hashing.md) と同一パターン） |
| 有効期限 (expires_at) | 待ちが使用可能な期限。この時刻を含めてそれ以降は失効扱い |

## ビジネスルール

- トークンは `crypto/rand` による32バイトのランダム値を base64url（パディングなし）でエンコードして生成する（[ADR-033](../adr/ADR-033-session-token-hashing.md) と同一パターン）
- `two_factor_challenges` には平文トークンを保存せず、SHA-256ハッシュ値だけを保存する
- 有効期限は作成から5分とする（`ExpiresAt = CreatedAt + 5分`）。5分ちょうどの時刻は失効扱い
- 1アカウントに複数の待ちを持てる（複数の端末で同時にログインしても、互いの待ちを無効にしないため。詳細仕様「2段階目の待ちの状態」）
- 同じブラウザで再びパスワードを送信して2段階目に進んだ場合は、Cookieを新しい待ちのトークンで上書きする（古い待ちは `ExpiresAt` で自然に無効になる。1段階目のユースケースは、既存の同じユーザーの待ちを削除しない）
- 2段階目に成功したら、使った待ちを削除する（one-shot。詳細仕様「ログイン」の7）
- 2段階目のコードの誤入力でロック中になっても、待ちは削除しない（`ExpiresAt` まで残す。詳細仕様「ログイン」の9）
- そのアカウントのパスワードの変更・設定・再設定・2要素認証の無効化・退会では、同じトランザクションでそのアカウントのすべての待ちを削除する（詳細仕様「パスワードの再設定・変更・設定」「2要素認証の無効化」）
- トークンをログ・トレースに出さない（[情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)）

## 不変条件

- `ExpiresAt` は `CreatedAt` より未来（`ExpiresAt = CreatedAt + 5分`）
- `TokenHash` はシステム全体で一意

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrTwoFactorChallengeNotFound` | リクエストのトークンハッシュに一致するレコードがDBに存在しない（未発行・使用済みで削除・パスワード変更などで削除のいずれか） |
| `ErrTwoFactorChallengeExpired` | 一致するレコードはあるが `ExpiresAt` を過ぎている |

## 関連ドキュメント

- [PRD-016: 2要素認証](../prd/PRD-016-two-factor-authentication.md)
- [SPEC-016: 2要素認証 仕様書](../spec/SPEC-016-two-factor-authentication.md)
- [ADR-033: セッショントークンの生成・保存方式](../adr/ADR-033-session-token-hashing.md)
- [情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)
- [TwoFactorCredential ドメイン](./twofactorcredential.md)
- [User ドメイン](./user.md)
