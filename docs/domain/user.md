# User ドメイン

## 概要

ユーザーアカウントを表すドメイン。認証情報（メールアドレス・パスワードハッシュ）とプロフィール情報（表示名）を保持する。

## 用語定義

| 用語 | 説明 |
|---|---|
| User | システムに登録されたアカウント。ID・メールアドレス・表示名・パスワードハッシュ（パスワードを持たないアカウントでは空）・連続ログイン失敗回数・ロック解除時刻を持つ |
| パスワードを持たないアカウント | SSOで作成し、パスワードを設定していないアカウント。パスワードを再設定するとパスワードを持つアカウントになる |
| Email | メールアドレスを表す値オブジェクト。生成時にフォーマット検証を行い、不正な値は生成できない |
| Password | パスワードを表す値オブジェクト。生成時に長さを検証し bcrypt でハッシュ化する。User が保持するのはハッシュのみ |
| 連続ログイン失敗回数 (failed_login_count) | 直近のログイン成功・パスワード再設定・SSOでの連携成功・ロックのいずれかから、ロック中でないときに連続して失敗した回数。0 以上4以下の整数 |
| ロック解除時刻 (locked_until) | この時刻までログインを拒否する。NULL または `now` 以下の値は未ロック扱い |

## ビジネスルール

- メールアドレスはシステム全体で一意でなければならない
- パスワードは 8 文字以上 128 文字以下でなければならない
- パスワードは平文のまま保存してはならない（常にハッシュ化して保存する）
- ユーザー作成時には Password 値オブジェクトを介してのみパスワードを受け付ける
- SSOでのアカウント登録だけは、パスワードを持たないアカウントを作成できる（[SPEC-012](../spec/SPEC-012-sso-login.md)）。それ以外の作成経路では Password 値オブジェクトを必須にする
- パスワードを持たないアカウントでのパスワード照合は、常に不一致とする
- パスワードを持つアカウントは、現在のパスワードと一致する本人確認のうえ新しいパスワードに変更できる（[SPEC-014](../spec/SPEC-014-account-management.md)）。変更後は `HasPassword()` が引き続き `true` になる
- パスワードを持たないアカウントは、セッションの本人確認済みのうえパスワードを設定できる（[SPEC-014](../spec/SPEC-014-account-management.md)）。設定後は `HasPassword()` が `true` になり、以降はメールアドレス + パスワードでもログインできる
- 登録メールアドレスは、本人確認済みと確認メールのリンクを開く2段階のうえ、新しいメールアドレスに変更できる（[SPEC-014](../spec/SPEC-014-account-management.md)）。新しいメールアドレスは `Email` 値オブジェクトで検証した値で、現在のアドレスと大文字・小文字を区別せずに比較して一致しないこと
- ユーザーは本人確認済みのうえで退会（物理削除）できる。アカウントに属するデータは外部キーの `ON DELETE CASCADE` で同時に削除される（[SPEC-014](../spec/SPEC-014-account-management.md)）

### アカウントロック

- ロック中でないときの失敗で、加算後の `failed_login_count` が5以上になった時点でアカウントをロックする。ロックは `locked_until = now + 15分` と `failed_login_count = 0` を同時に設定して表現する（ロック中は加算しないため、自動解除後は0から数える）。ロック中の失敗では `failed_login_count`・`locked_until` を変えない
- ロック中の判定は `locked_until IS NOT NULL AND locked_until > now`。`locked_until <= now` は自動解除済みとして未ロック扱い
- 1回のロック期間（`locked_until` が更新されてから自動解除までの間）に、ロック通知メールは1通だけ送る
- 以下のいずれかで `failed_login_count` を 0 に、`locked_until` を NULL に戻す
  - ログインに成功したとき。2要素認証が有効なアカウントのメールアドレス + パスワードでのログインは、2段階目に成功したときだけ0に戻す。1段階目でパスワードが一致しても0に戻さない（[SPEC-016](../spec/SPEC-016-two-factor-authentication.md)、PDM判断。パスワードを知った第三者が2つ目の要素を15分あたり5回を超えて試せないようにするため）
  - パスワードを再設定したとき
  - パスワードを変更したとき（[SPEC-014](../spec/SPEC-014-account-management.md)）
  - SSOでの既存アカウントへの連携に成功した（ロック中でなく、本人確認のパスワードが一致した）とき（[SPEC-012](../spec/SPEC-012-sso-login.md)）
  - 2要素認証を無効にした（ロック中でなく、本人確認に成功した）とき（[SPEC-016](../spec/SPEC-016-two-factor-authentication.md)）
  - リカバリーコードを再発行した（ロック中でなく、本人確認に成功した）とき（[SPEC-016](../spec/SPEC-016-two-factor-authentication.md)）
- 加算・ロック・ロック通知メールの送信要求は同一トランザクション（[ADR-024](../adr/ADR-024-transaction-management.md)）で行い、users 行を `SELECT ... FOR UPDATE` でロックしてから値を読み直して判定することで、同じアカウントへの同時のログインを直列化する。送信要求は [SPEC-010](../spec/SPEC-010-email-notification.md) のアウトボックスに参加する
- 未登録のメールアドレスに対する失敗は数えない（登録済みの User に対してだけ加算する）
- パスワードを持たないアカウントに対するパスワードでのログイン失敗は数えない。SSOでの既存アカウントへの連携時の本人確認の失敗は、ログイン失敗と同じく数える（[SPEC-012](../spec/SPEC-012-sso-login.md)）
- 2要素認証の有効化の確定でのコードの誤入力は数えない（ログイン中かつ本人確認済みの操作で、パスワードを知った第三者が2つ目の要素を試す経路にならないため）。2段階目・連携・無効化・再発行での、パスワード・認証アプリのコード・リカバリーコードの誤入力は、ログイン失敗と同じく数える。1回の送信でパスワードとコードの両方が誤っていても、加算は1回までとする（[SPEC-016](../spec/SPEC-016-two-factor-authentication.md)）

## 不変条件

- `0 <= failed_login_count <= 4`（5以上になる加算ではロックして0に戻すため）
- ロックを設定するとき、`locked_until` は設定した時刻の15分後

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrUserNotFound` | 指定した ID またはメールアドレスのユーザーが存在しない |
| `ErrEmailTaken` | 登録しようとしたメールアドレスがすでに使われている |
| `ErrInvalidEmail` | メールアドレスのフォーマットが不正 |
| `ErrPasswordTooShort` | パスワードが 8 文字未満 |
| `ErrPasswordTooLong` | パスワードが 128 文字を超えている |
| `ErrPasswordNotSet` | パスワードを持たないアカウントのパスワードを変更しようとした |
| `ErrPasswordAlreadySet` | パスワードを持つアカウントにパスワードを設定しようとした |

## 関連ドキュメント

- [PRD-001: ユーザー認証](../prd/PRD-001-auth.md)
- [PRD-011: アカウントロック・パスワードリセット](../prd/PRD-011-account-lock-password-reset.md)
- [PRD-013: アカウント管理](../prd/PRD-013-account-management.md)
- [PRD-016: 2要素認証](../prd/PRD-016-two-factor-authentication.md)
- [SPEC-001: ユーザー認証仕様](../spec/SPEC-001-auth.md)
- [SPEC-011: アカウントロック・パスワードリセット 仕様書](../spec/SPEC-011-account-lock-password-reset.md)
- [SPEC-012: SSOログイン 仕様書](../spec/SPEC-012-sso-login.md)
- [SPEC-014: アカウント管理 仕様書](../spec/SPEC-014-account-management.md)
- [SPEC-016: 2要素認証 仕様書](../spec/SPEC-016-two-factor-authentication.md)
- [UserIdentity ドメイン](./useridentity.md)
- [EmailChangeRequest ドメイン](./emailchangerequest.md)
- [TwoFactorCredential ドメイン](./twofactorcredential.md)
- [ADR-001: クリーンアーキテクチャ採用](../adr/ADR-001-clean-architecture.md)
- [ADR-024: トランザクション管理層](../adr/ADR-024-transaction-management.md)
- [Session ドメイン](./session.md)
- [PasswordResetToken ドメイン](./passwordresettoken.md)
