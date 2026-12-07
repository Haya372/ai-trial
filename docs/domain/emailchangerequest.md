# EmailChangeRequest ドメイン

## 概要

ログイン中のユーザーが登録メールアドレスの変更を申請したときに発行する確認リンク1件を表すドメイン。受信者は新しいメールアドレスに届く確認メールのリンクから変更を確定する。確定で消費され、以後は使用できない。

## 用語定義

| 用語 | 説明 |
|---|---|
| EmailChangeRequest | 確認リンク1件を表す集約ルート。ID・対象ユーザーID・トークンハッシュ・変更先メールアドレス・有効期限を持つ。`User` 集約とは別集約 |
| トークン (token) | 確認リンクに含まれる平文の値。発行時に一度だけ払い出し、DBには保存しない |
| トークンハッシュ (token_hash) | トークンのSHA-256ハッシュ値（16進文字列）。DBにはこの値のみ保存する |
| 変更先メールアドレス (new_email) | 申請時に入力された新しいメールアドレス。前後の空白を除去し、`Email` 値オブジェクトで形式検証した値を保存する |
| 有効期限 (expires_at) | トークンが使用可能な期限。この時刻を含めてそれ以降は失効扱い |

## ビジネスルール

- トークンは `crypto/rand` による32バイトのランダム値をbase64url（パディングなし）でエンコードして生成する（[ADR-033](../adr/ADR-033-session-token-hashing.md) と同一パターン）
- `email_change_requests` には平文トークンを保存せず、SHA-256ハッシュ値だけを保存する。平文トークンを含む確認リンクは、確認メールが送信待ちの間だけ `email_notifications.template_params` に保持し、送信完了・送信失敗になった時点で削除する（[SPEC-014](../spec/SPEC-014-account-management.md)・[ADR-039](../adr/ADR-039-email-template-params-storage.md)）
- 有効期限は発行から24時間とする（`expires_at = created_at + 24時間`）
- 有効期限ちょうどの時刻は失効済みとして扱う（`now >= expires_at` で失効）
- 同じユーザーに対して新しい確認リンクを発行するとき、対象ユーザーの users 行を `SELECT ... FOR UPDATE` でロックしてから、同じユーザーの既存の確認リンクをすべて削除する（同時の申請を直列化し、未使用の確認リンクを1件だけ残す）
- 変更の確定（使用）に成功したら、そのトークンのレコードを削除する（使用済みとして残さない）
- 対象ユーザーのパスワードを変更・設定・再設定したときも、そのユーザーの確認リンクを削除する（[SPEC-014](../spec/SPEC-014-account-management.md)。アカウントを取り戻した後に、攻撃者が申請した確認リンクを使わせないため）
- トークンの平文・トークンハッシュ・変更先メールアドレスをログ・トレースに出さない（[情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)）

## 不変条件

- `expires_at` は `created_at` より未来
- トークンハッシュは全体で一意
- 任意の1ユーザーが同時に保持する未使用の確認リンクは0件または1件（新規発行で既存を削除するため）

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrEmailChangeRequestNotFound` | リクエストのトークンハッシュに一致するレコードがDBに存在しない（未発行・使用済みで削除・新規発行で削除・ユーザー削除のいずれか） |
| `ErrEmailChangeRequestExpired` | 一致するレコードはあるが `expires_at` を過ぎている |

## 関連ドキュメント

- [PRD-013: アカウント管理](../prd/PRD-013-account-management.md)
- [SPEC-014: アカウント管理 仕様書](../spec/SPEC-014-account-management.md)
- [ADR-033: セッショントークンの生成・保存方式](../adr/ADR-033-session-token-hashing.md)
- [情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)
- [User ドメイン](./user.md)
