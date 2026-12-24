# TotpRegistration ドメイン

## 概要

2要素認証の登録待ちの状態1件を表すドメイン。「2要素認証を有効にする」ダイアログを開いたときに、新しい秘密鍵を暗号化して保存し、同じダイアログで有効化を確定したらこの登録待ちは消費される。1アカウントにつき1件だけ保持し、10分で失効する。

## 用語定義

| 用語 | 説明 |
|---|---|
| TotpRegistration | 登録待ちの状態1件を表す集約ルート。`UserID`・`EncryptedSecret`・`KeyVersion`・`SessionID`・`ExpiresAt`・`CreatedAt` を持つ。`User` 集約とは別集約 |
| EncryptedSecret | 登録待ちの秘密鍵を AES-256-GCM で暗号化したバイト列（有効化の確定時に復号する）。`TwoFactorCredential` と同じ形式 |
| KeyVersion | 暗号化に使った鍵の世代（`TwoFactorCredential` と同じ） |
| SessionID | 登録を開始したセッションのID。確定は同じセッションからだけ受け付ける |
| ExpiresAt | 登録待ちの有効期限（`CreatedAt + 10分`） |

## ビジネスルール

- 登録待ちは、パスワードを持ち、2要素認証が無効で、本人確認が有効期限内（[SPEC-014](../spec/SPEC-014-account-management.md) の `reauthenticated_at + 10分 > now`）のユーザーだけが開始できる（[SPEC-016](../spec/SPEC-016-two-factor-authentication.md) の「登録待ちの状態」）
- 有効期限は作成から10分とする（`ExpiresAt = CreatedAt + 10分`）。10分ちょうどの時刻は失効扱い
- 1アカウントにつき1件だけ保持する。新しく開始するときは、同じユーザーの古い登録待ちをすべて削除してから保存する
- 有効化の確定は、登録を開始した `SessionID` と同じセッションからだけ受け付ける（別の端末・セッションでの確定は失効と同じ扱い）
- 有効化の確定は、本人確認の有効期限を確認しない（開始の時点で確認しており、開始から確定までにQRコードの読み取りで10分近くかかっても確定できるようにするため。詳細仕様）
- 有効化の確定でのコードの誤入力は、失敗回数に加算しない（ログイン中のセッションと本人確認が済んだ状態での操作で、パスワードを知った第三者が2つ目の要素を試す経路にならないため。詳細仕様）
- `VerifyCode(cipher, plainCode, now)` は、登録待ちの `EncryptedSecret` を復号し、現在の時間ステップ `T` と前後1ステップ（`T-1`・`T+1`）のどれかで `plainCode` と一致するかを確認し、一致したステップを返す。確定用途のため `LastUsedTimeStep` は保持しない。復号の失敗は `ErrTotpCodeMismatch` ではなく内部エラーとして返す
- `Confirm({SessionID, PlainCode, Now}, cipher, hasher)` は、セッションと有効期限を確認し（`ErrTotpRegistrationSessionMismatch`・`ErrTotpRegistrationExpired`）、`VerifyCode` と同じ照合でコードを確かめてから、一致したステップを `LastUsedTimeStep` の初期値とする `TwoFactorCredential` をリカバリーコード10個とともに生成する（確定に使ったコードをログインで再利用させないため）。登録待ちの `KeyVersion` が `SecretCipher` の最新の世代より古い場合は、復号した秘密鍵を最新の世代で暗号化し直す（[ADR-051](../adr/ADR-051-two-factor-secret-encryption.md) の決定5・7）
- セッションが削除された場合は、登録待ちも削除する（DBの `ON DELETE CASCADE`。[SPEC-016](../spec/SPEC-016-two-factor-authentication.md) のDB設計）
- 秘密鍵をログ・トレースに出さない（[情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)）

## 不変条件

- `ExpiresAt` は `CreatedAt` より未来（`ExpiresAt = CreatedAt + 10分`）
- `(UserID)` はシステム全体で一意（1アカウントにつき1件）

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrTotpRegistrationNotFound` | 対象ユーザーの登録待ちが存在しない（未開始・期限切れで削除・有効化で削除・パスワード変更などで削除のいずれか） |
| `ErrTotpRegistrationExpired` | 登録待ちはあるが `ExpiresAt` を過ぎている |
| `ErrTotpRegistrationSessionMismatch` | 確定を要求したセッションのIDが、登録を開始した `SessionID` と一致しない |
| `ErrTotpCodeMismatch` | 認証アプリのコードが不一致（形式不正を含む）。[TwoFactorCredential ドメイン](./twofactorcredential.md) と同じエラーを返す |

## 関連ドキュメント

- [PRD-016: 2要素認証](../prd/PRD-016-two-factor-authentication.md)
- [SPEC-016: 2要素認証 仕様書](../spec/SPEC-016-two-factor-authentication.md)
- [情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)
- [TwoFactorCredential ドメイン](./twofactorcredential.md)
- [Session ドメイン](./session.md)
- [User ドメイン](./user.md)
