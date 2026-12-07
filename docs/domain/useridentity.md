# UserIdentity ドメイン

## 概要

ユーザーのアカウントに連携した外部IdPのアカウントを表すドメイン。SSOでのアカウント登録時、または既存アカウントへの連携時に1件作成し、以後のSSOログインでアカウントを特定するのに使う。

## 用語定義

| 用語 | 説明 |
|---|---|
| UserIdentity | IdPアカウントの連携1件を表す集約ルート。ID・ユーザーID・IdP・IdPアカウントID・連携日時を持つ。`User` 集約とは別集約 |
| IdP (provider) | 連携先のIDプロバイダーの識別子（例: `mock`） |
| IdPアカウントID (subject) | IdPでのアカウントID。IDトークンの `sub` クレームの値 |

## ビジネスルール

- アカウントは、メールアドレスではなく IdP と IdPアカウントID の組で特定する。連携後にIdP側でメールアドレスが変わっても、同じアカウントに連携したままとする（[ADR-043](../adr/ADR-043-oidc-identity-provider-abstraction.md)）
- 1つのアカウントに連携できるIdPアカウントは、IdPごとに1つまでとする
- 1つのIdPアカウントは、1つのアカウントにだけ連携できる
- 連携は、IdP側でメールアドレスが確認済みのIdPアカウントについてだけ作成する
- 既存アカウントへの連携は、そのアカウントのパスワードでの本人確認に成功した場合だけ作成する（[SPEC-012](../spec/SPEC-012-sso-login.md)）
- 連携の付け替えは行わない（[PRD-012](../prd/PRD-012-sso-login.md) の非目標）
- 連携の解除は、パスワードを持つアカウントで、セッションの本人確認済みのうえ行える。解除すると、そのユーザーとIdPの組の連携を削除する（[SPEC-014](../spec/SPEC-014-account-management.md)）。パスワードを持たないアカウントの連携は解除できない（解除するとログインできなくなるため）
- パスワードを持たないアカウントには、連携が必ず1件ある
- ユーザーを削除したときは、連携も削除する

## 不変条件

- IdP と IdPアカウントID の組は全体で一意
- ユーザーID と IdP の組は全体で一意

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrUserIdentityNotFound` | 指定したIdPとIdPアカウントIDの組、またはユーザーIDとIdPの組に一致する連携がない |
| `ErrPasswordRequiredForUnlink` | パスワードを持たないアカウントの連携を解除しようとした |
| `ErrIdentityAlreadyLinked` | 連携しようとしたIdPアカウントが別のアカウントに連携済み、または対象のアカウントに同じIdPの別のIdPアカウントが連携済み |

## 関連ドキュメント

- [PRD-012: SSOログイン](../prd/PRD-012-sso-login.md)
- [SPEC-012: SSOログイン 仕様書](../spec/SPEC-012-sso-login.md)
- [PRD-013: アカウント管理](../prd/PRD-013-account-management.md)
- [SPEC-014: アカウント管理 仕様書](../spec/SPEC-014-account-management.md)
- [ADR-043: SSOのプロトコルとIdPの抽象化](../adr/ADR-043-oidc-identity-provider-abstraction.md)
- [User ドメイン](./user.md)
- [SSOLinkRequest ドメイン](./ssolinkrequest.md)
