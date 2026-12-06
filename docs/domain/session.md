# Session ドメイン

## 概要

認証済みユーザーのセッションを表すドメイン。セッションは PostgreSQL に保存され、HTTP-Only Cookie でセッション ID を管理する。

## 用語定義

| 用語 | 説明 |
|---|---|
| Session | ユーザーの認証セッション。ID・ユーザー ID・有効期限・本人確認時刻を持つ |
| 本人確認時刻 (reauthenticated_at) | 直近の本人確認（パスワード再入力・IdPでの再認証）の成功時刻。NULL は未確認。本人確認済みの判定は `reauthenticated_at IS NOT NULL AND reauthenticated_at + 10分 > now`（[SPEC-013](../spec/SPEC-013-account-management.md)） |

## ビジネスルール

- セッションは有効期限を持ち、期限切れのセッションは無効とみなす
- ログアウト時はセッションレコードを削除する
- ユーザー削除時はそのユーザーの全セッションを削除する
- セッションドメインはユーザー情報（メールアドレス・表示名）を持たない。必要な場合は User リポジトリから別途取得する

### 本人確認

- 本人確認が必要な操作（メールアドレスの変更の申請・パスワードの設定・IdP連携の解除・退会）は、操作のAPIがセッションの本人確認が有効期限内であることを確認してから処理する（[SPEC-013](../spec/SPEC-013-account-management.md)）
- 本人確認の有効期限は、本人確認に成功した時刻から10分とする。有効期限ちょうどの時刻は切れとして扱う
- 本人確認はセッションごとに保持する。同じユーザーの他のセッションには影響しない
- 本人確認に成功したとき、そのセッションの `reauthenticated_at` を成功した時刻にする
- パスワードの変更（現在のパスワードを本人確認に使う操作）は、成功したセッションの `reauthenticated_at` を成功した時刻にする

## 関連ドキュメント

- [PRD-001: ユーザー認証](../prd/PRD-001-auth.md)
- [PRD-013: アカウント管理](../prd/PRD-013-account-management.md)
- [SPEC-001: ユーザー認証仕様](../spec/SPEC-001-auth.md)
- [SPEC-013: アカウント管理 仕様書](../spec/SPEC-013-account-management.md)
- [ADR-020: セッション管理](../adr/ADR-020-session-management.md)
- [ADR-001: クリーンアーキテクチャ採用](../adr/ADR-001-clean-architecture.md)
- [User ドメイン](./user.md)
