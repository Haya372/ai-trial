# TwoFactorCredential ドメイン

## 概要

ユーザーの有効な2要素認証の設定1件を表すドメイン。TOTP（RFC 6238）の秘密鍵・有効化時刻・直近に受け付けた時間ステップ・未使用のリカバリーコードを保持する。有効化で生成され、無効化で削除される。

## 用語定義

| 用語 | 説明 |
|---|---|
| TwoFactorCredential | 有効な2要素認証の設定1件を表す集約ルート。`UserID`・`EncryptedSecret`・`KeyVersion`・`LastUsedTimeStep`・`EnabledAt`・`CreatedAt` と、未使用の `RecoveryCode` のコレクションを持つ。`User` 集約とは別集約 |
| Secret | TOTPの秘密鍵。20バイト（160ビット。RFC 4226 推奨値）のランダム値 |
| EncryptedSecret | `Secret` を AES-256-GCM で暗号化したバイト列（ノンス・認証タグを含む。AAD はユーザーIDと `KeyVersion`）。DBにはこれだけを保存する（[ADR-051](../adr/ADR-051-two-factor-secret-encryption.md)） |
| KeyVersion | 暗号化に使ったマスター鍵の世代（[ADR-051](../adr/ADR-051-two-factor-secret-encryption.md)） |
| LastUsedTimeStep | 直近に受け付けた認証アプリのコードの時間ステップ番号（`floor(unix / 30)`）。有効化では、確定に使ったコードの時間ステップを初期値にする（DBの既定値 `0` は値を渡さない場合だけ使われる）。これ以前の時間ステップのコードは正しくても受け付けない（再利用防止） |
| EnabledAt | 2要素認証を有効にした時刻。アカウント設定画面の「有効（{YYYY年M月D日}に有効化）」の表示に使う |
| RecoveryCode | 1個のリカバリーコード。Crockford Base32（`0-9`・`a-z` から `i`・`l`・`o`・`u` を除いた32文字）から選んだ10文字（50ビット）。`CodeHash` としてだけDBに保存し、平文は保存しない |
| CodeHash | リカバリーコードの HMAC-SHA256 の値（ユーザーIDを入力に含める）。HMAC の鍵の世代 `KeyVersion` と組で保存する（[ADR-052](../adr/ADR-052-recovery-code-hashing.md)） |
| SecretCipher | `Secret` を最新の世代のマスター鍵で暗号化し、`EncryptedSecret` を保存された `KeyVersion` の鍵で復号するインターフェース（`domain/totp`。[ADR-051](../adr/ADR-051-two-factor-secret-encryption.md)）。`TotpRegistration` と共用する。実装はInfrastructure層に置く |
| RecoveryCodeHasher | 正規化したリカバリーコードの `CodeHash` を、指定した `KeyVersion` の鍵で計算するインターフェース（[ADR-052](../adr/ADR-052-recovery-code-hashing.md)）。実装はInfrastructure層に置く |

## ビジネスルール

- `Secret` は `crypto/rand` による20バイトのランダム値を生成し、画面にはBase32（パディングなし、英大文字）として渡す。DBには AES-256-GCM で暗号化したバイト列だけを保存する（[SPEC-016](../spec/SPEC-016-two-factor-authentication.md) の「秘密情報の扱い」）。平文の `Secret` は、生成直後と、コードの照合のために復号した直後だけメモリで扱う（QRコード・Base32を返すのは登録の開始の応答だけ）
- 認証アプリのコードの照合は、現在の時間ステップ `T = floor(unix / 30)` と、その前後1ステップ（`T-1`・`T+1`）のコードを受け付ける（合わせて90秒の幅。端末とサーバーの時計のずれを許容するため）
- 照合で一致した時間ステップ `T'` が `LastUsedTimeStep` 以下の場合は、受け付けずに不一致として扱う（詳細仕様「認証アプリ」の再利用防止）。一致を返す場合は `LastUsedTimeStep` を `T'` に更新した新しい `TwoFactorCredential` を返す。同じコードが複数の時間ステップで一致した場合は、最も新しい時間ステップを `T'` とする（古いほうを記録すると、新しいほうのステップで同じコードを再び受け付けてしまうため）
- `Enable` は、有効化を確定したコードの時間ステップを `LastUsedTimeStep` の初期値として受け取り、`RecoveryCode` を10個生成した `TwoFactorCredential` と平文のリカバリーコード10個を返す
- `VerifyCode(cipher, plainCode, now)` は、コードが一致し、集約の `KeyVersion` が `SecretCipher` の最新の世代より古い場合、最新の世代で暗号化し直した `EncryptedSecret`・`KeyVersion` を持つ集約を返す（[ADR-051](../adr/ADR-051-two-factor-secret-encryption.md) の決定7）。復号の失敗は `ErrTotpCodeMismatch` ではなく内部エラーとして返す
- `VerifyCode(cipher, plainCode, now)` は、`plainCode` の前後の空白を除去した値が半角数字6桁でない場合は不一致として扱う（画面は送らないが、API直叩き向けの既定の振る舞い）
- `ConsumeRecoveryCode(hasher, plainCode)` は、`plainCode` を正規化（前後の空白・`-`・内部の空白を除去し、英小文字に変換）してから `CodeHash` と照合する。正規化後が10文字でない場合も、照合したうえで不一致として扱う（タイミングの差で正規化失敗を区別させないため）。一致した場合は、該当する `RecoveryCode` を削除した新しい `TwoFactorCredential`・削除した `RecoveryCode`（リポジトリでの削除に使う）・残り個数を返す。`CodeHash` は各 `RecoveryCode` の `KeyVersion` ごとに計算して照合する
- `ReissueRecoveryCodes(hasher, now)` は、未使用の `RecoveryCode` を10個生成して差し替えた新しい `TwoFactorCredential` と、平文のリカバリーコード10個（画面表示用。`xxxxx-xxxxx` 形式）を返す。新しい `RecoveryCode` は `RecoveryCodeHasher` の最新の世代で計算する。古いリカバリーコードはすべて削除する
- 有効化・再発行で発行する `RecoveryCode` は、常に10個（詳細仕様「リカバリーコード」）
- 1ユーザーにつき1件だけ保持する（`(UserID)` は一意）。有効化で生成し、無効化で削除する
- `Secret`・平文の `RecoveryCode`・認証アプリのコードをログ・トレースに出さない（[情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)）
- 平文の `RecoveryCode` を集約の外に出すのは、有効化・再発行の直後（発行時の応答）だけ（詳細仕様「リカバリーコード」）。発行後に取得できるのは未使用の個数だけとする

## 不変条件

- `EncryptedSecret` は空にできない
- `LastUsedTimeStep` は負の値にできない（`>= 0`）
- 未使用の `RecoveryCode` は0個以上10個以下（有効化・再発行直後は10個、ログインで使うたびに1個減る）
- 未使用の `RecoveryCode` どうしで `CodeHash` は重複しない。各 `RecoveryCode` の `KeyVersion` は1以上
- `(UserID)` はシステム全体で一意

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrTwoFactorNotEnabled` | 対象ユーザーの `TwoFactorCredential` が存在しない（無効化済み・未有効化） |
| `ErrTwoFactorAlreadyEnabled` | 対象ユーザーに有効な `TwoFactorCredential` がすでに存在するのに、有効化しようとした |
| `ErrTotpCodeMismatch` | 認証アプリのコードが不一致（形式不正・時間ステップ `LastUsedTimeStep` 以下での一致を含む） |
| `ErrRecoveryCodeMismatch` | リカバリーコードが不一致（形式不正・使用済み・再発行前のものを含む） |

## 関連ドキュメント

- [PRD-016: 2要素認証](../prd/PRD-016-two-factor-authentication.md)
- [SPEC-016: 2要素認証 仕様書](../spec/SPEC-016-two-factor-authentication.md)
- [ADR-024: トランザクション管理層](../adr/ADR-024-transaction-management.md)
- [ADR-033: セッショントークンの生成・保存方式](../adr/ADR-033-session-token-hashing.md)
- [情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)
- [User ドメイン](./user.md)
- [TotpRegistration ドメイン](./totpregistration.md)
- [TwoFactorChallenge ドメイン](./twofactorchallenge.md)
