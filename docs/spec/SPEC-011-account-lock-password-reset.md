# アカウントロック・パスワードリセット 仕様書

- 作成日: 2026-11-28
- 更新日: 2026-12-20（[SPEC-016](./SPEC-016-two-factor-authentication.md) により、2要素認証が有効なアカウントで失敗回数を0に戻す条件と、パスワードの再設定で2段階目の待ちの状態を削除することを追記）、2026-12-06（[SPEC-014](./SPEC-014-account-management.md) により、パスワードの再設定で未使用のメールアドレス変更の確認リンクを無効にすることを追記）、2026-11-30（SPEC-012 によるログイン失敗の表示の変更、パスワードを持たないアカウントの扱い、失敗回数を0に戻す条件へのSSOでの連携成功を追記）
- ステータス: PDM合意済

## PRD参照

- PRD: PRD-011 アカウントロック・パスワードリセット（`docs/prd/PRD-011-account-lock-password-reset.md`）
- Issue: #461

## 対象機能

パスワードを5回連続で間違えたアカウントを15分間ロックし、ロックしたことを登録メールアドレスへ知らせる機能と、メールで届くリンクからパスワードを再設定する機能。ロックしたことはログイン画面に出さず、通常のログイン失敗と同じ表示にする。メールの送信には [SPEC-010 メール通知基盤](./SPEC-010-email-notification.md) を使う。

## 詳細仕様

### 基本フロー

#### ログイン（SPEC-001 のログインを変更する）

1. ユーザーがメールアドレスとパスワードを入力してログインを送信する
2. メールアドレスでユーザーを検索する
3. パスワードとハッシュを照合する。ユーザーが存在しない場合・パスワードを持たないアカウント（[SPEC-012](./SPEC-012-sso-login.md)）の場合もダミーのハッシュと照合する
4. アカウントがロック中でなく、パスワードが一致した場合、失敗回数を0に戻し、セッションを発行してHTTP-Only Cookieに保存する。2要素認証が有効なアカウントでは、失敗回数を戻さず、セッションも発行せずに2段階目へ進む（[SPEC-016](./SPEC-016-two-factor-authentication.md)）
5. カレンダー画面へリダイレクトする

#### ログイン失敗とアカウントロック

1. 登録済みのアカウントで、ロック中でないときにパスワードが一致しなかった場合、そのアカウントの失敗回数を1加算する
2. 加算後の失敗回数が5になった場合、そのアカウントをその時点から15分間ロックし、失敗回数を0に戻す
3. ロックしたのと同じ処理の中で、ロック通知メールの送信を要求する
4. ログイン画面には「メールアドレスまたはパスワードが正しくありません。SSOで登録した場合は「SSOでログイン」をお使いください。」を表示する（パスワードの不一致・未登録のメールアドレス・ロック中・パスワードを持たないアカウントのどれでも同じ表示にする。SSOの案内とパスワードを持たないアカウントは [SPEC-012](./SPEC-012-sso-login.md) で追加）

#### ロック中のログイン

1. ロック中のアカウントでログインを送信する
2. パスワードの照合は行うが、一致してもしなくてもログインを拒否する
3. 失敗回数の加算・ロックの延長・ロック通知メールの送信は行わない
4. ログイン画面には通常のログイン失敗と同じ表示を出す

#### ロックの自動解除

1. ロックしてから15分経過すると、そのアカウントはロック中ではなくなる
2. 失敗回数はロックしたときに0に戻しているため、ロックが解除された後は0から数える

#### パスワード再設定の申請

1. ユーザーがログイン画面の「パスワードを忘れた方」から再設定申請画面を開く
2. メールアドレスを入力して申請を送信する
3. 登録済みのメールアドレスの場合（パスワードを持たないアカウントを含む。[SPEC-012](./SPEC-012-sso-login.md)）、そのアカウントの未使用の再設定リンクをすべて無効にし、新しい再設定リンクを発行し、再設定メールの送信を要求する
4. 未登録のメールアドレスの場合、何もしない
5. 登録の有無にかかわらず、画面に「登録済みのメールアドレスであれば、パスワード再設定用のメールを送信しました」を表示する

#### パスワードの再設定

1. ユーザーが再設定メールのリンクを開き、再設定画面を表示する
2. 新しいパスワードを入力して送信する
3. 再設定リンクが有効（発行から30分以内・未使用・より新しいリンクが発行されていない）であることを確認する
4. 新しいパスワードでパスワードハッシュを更新する（パスワードを持たないアカウントでは、パスワードを設定する。[SPEC-012](./SPEC-012-sso-login.md)）
5. 失敗回数を0に戻し、ロックを解除する
6. そのアカウントのログインセッションをすべて削除する
7. そのアカウントの未使用のメールアドレス変更の確認リンク（[SPEC-014](./SPEC-014-account-management.md)）を無効にする
8. そのアカウントの2段階目の待ちの状態（[SPEC-016](./SPEC-016-two-factor-authentication.md)）をすべて削除する。2要素認証の設定は変えない
9. 使った再設定リンクを無効にする
10. 4〜9は1つのトランザクションで行う
11. 「パスワードを再設定しました」を表示し、ログイン画面へ遷移する。自動ではログインしない

### 制約条件

#### アカウントロック

- 失敗回数は登録済みのアカウントごとに数える。未登録のメールアドレスでの失敗と、パスワードを持たないアカウント（[SPEC-012](./SPEC-012-sso-login.md)）への失敗は数えない
- ロックするのは、ロック中でないときの連続失敗が5回になったとき。ロック時間は15分で固定し、失敗回数に応じて延長しない
- 失敗回数を0に戻すのは、ログインに成功したとき・ロックしたとき・パスワードを再設定したとき・SSOでの既存アカウントへの連携に成功したとき（[SPEC-012](./SPEC-012-sso-login.md)）。2要素認証が有効なアカウントのメールアドレス + パスワードでのログインでは、2段階目に成功したときだけ0に戻す（[SPEC-016](./SPEC-016-two-factor-authentication.md)）
- ログイン（成功・失敗とも）・再設定の申請・パスワードの再設定は、対象アカウントの users 行を `SELECT ... FOR UPDATE` でロックしてから、ロック状態・失敗回数・パスワードハッシュを読み直して判定・更新する。同じアカウントへの同時のリクエストを直列化し、ロック後の正解パスワードでのログイン・加算漏れ・ロックの延長・再設定と並行したセッション発行を防ぐ
- ただし、パスワードを持たないアカウント（[SPEC-012](./SPEC-012-sso-login.md)）へのログインは、users 行をロックせず、`FindByEmail` で読んだ値だけで不一致として扱う（失敗回数・ロックを変えず、セッションも発行しないため、直列化する必要がない）。照合中に再設定でパスワードが設定された場合も不一致として扱い、ユーザーの再試行で新しいパスワードでのログインになる
- users 行と password_reset_tokens 行の両方をロックする処理は、users 行を先にロックする（デッドロックを防ぐため）
- ロック通知メールの送信要求は、失敗回数の更新・ロックと同じトランザクションで行う（SPEC-010 のアウトボックス方式）
- ロック通知メールは1回のロックにつき1通だけ送る

#### 表示とタイミング

- ログイン失敗時の表示は、メールアドレスとパスワードのどちらが誤っているか、アカウントがロック中かどうかを区別しない
- ロック中のアカウント・未登録のメールアドレス・形式が不正なパスワードでも、パスワードの照合（bcrypt）を1回行う（#240 のタイミング対策と同じ方針）。形式が不正なパスワードは、ダミーのハッシュと照合してから不一致として扱う
- 登録済みのアカウントでは users 行のロックと更新、再設定の申請ではトークンの発行とメールの送信要求があるため、未登録の場合よりDBの処理の分だけ応答が遅くなる。この差は許容し、表示・HTTPステータス・レスポンスボディと bcrypt の回数だけを揃える
- パスワード再設定の申請画面の表示・APIの応答は、メールアドレスの登録の有無で区別しない

#### パスワード再設定

- 新しいパスワードの条件は、SPEC-001 のサインアップと同じにする（8〜72文字、ASCII印字可能文字のみ、英大文字・英小文字・数字・記号を各1文字以上）
- 再設定リンクの有効期限は発行から30分とする
- 再設定リンクは1回使ったら無効にする
- 同じアカウントで新しく再設定を申請したら、それ以前に発行した未使用のリンクを無効にする
- 再設定リンクのトークンは、password_reset_tokens にはハッシュだけを保存する。平文のトークンを含む再設定リンクは、再設定メールが送信待ちの間だけ `email_notifications.template_params` に保持し、送信完了・送信失敗になった時点で削除する（SPEC-010・[ADR-039](../adr/ADR-039-email-template-params-storage.md)）
- 同じアカウントへの再設定の申請は間引かない（申請のたびにメールを送る）
- 再設定画面は、URLフラグメントからトークンを読み取ってメモリに保持した直後に、`history.replaceState` でURLから `#token=...` を消す（アドレスバー・ブラウザの履歴にトークンを残さないため）。画面を再読み込みしてトークンがない場合は、メールのリンクを開き直すよう表示する

#### メール

- ロック通知メールには、ロックしたことと、15分後に自動で解除されることと、パスワード再設定申請画面へのリンクを含める。身に覚えがない場合は第三者による試行の可能性があることも書く
- ロック通知メールのリンクは再設定申請画面へのリンクとし、再設定リンク（トークン）は発行しない
- 再設定メールには、再設定リンクと、30分で失効することを含める。申請に覚えがない場合はメールを無視してよいことも書く
- 再設定リンクのトークンをログ・トレースに出さない（`docs/guidelines/data-handling-guidelines.md`）

### エッジケース・境界値

- 失敗回数が4のときにパスワードが一致した → ログインに成功し、失敗回数を0に戻す
- 失敗回数が4のときに同じアカウントへ同時に2回失敗した → 先に users 行をロックした1件目で失敗回数が5になってロックされ、ロック通知メールを1通送る。2件目はロック中として扱い、失敗回数・ロック期限を変えない
- ロック前に送られた正しいパスワードでのログインが、同時の失敗でロックされた後に処理された → ロック中として扱い、ログインを拒否する
- ロックからちょうど15分経過した時点の試行 → ロック中ではないものとして扱う
- ロック中に正しいパスワードを入力した → ログインを拒否し、通常のログイン失敗と同じ表示にする
- ロック中にパスワードを再設定した → ロックを解除し、新しいパスワードでログインできる
- 未登録のメールアドレスで5回以上失敗した → ロックせず、表示も登録済みの場合と同じにする
- メールアドレスの形式が不正なまま再設定を申請した → 入力エラーを表示する（登録の有無には関係しない）
- 発行から30分を過ぎた再設定リンクで再設定した → 再設定せず、リンクが無効であることと、もう一度申請するよう表示する
- 使用済みの再設定リンク・より新しいリンクが発行されて無効になったリンクで再設定した → 30分を過ぎた場合と同じ表示にする
- 新しいパスワードが条件を満たさない → 条件を満たしていない項目を表示し、再設定リンクは無効にしない
- 新しいパスワードが現在のパスワードと同じ → 再設定を受け付ける（同じパスワードの再利用は禁止しない）
- 再設定中に別の端末でログインしていた → その端末のセッションも削除され、次の操作で未ログインとして扱われる
- 旧パスワードでのログインの照合中に再設定が完了した → 照合に使ったパスワードハッシュが users 行の現在の値と異なるため、セッションを発行せずログインを拒否する
- 再設定リンクを開いたままの状態で、同じアカウントのユーザーが削除された → リンクが無効な場合と同じ表示にする
- ログイン・再設定の申請で、メールアドレスでユーザーを見つけた後、users 行をロックする前にユーザーが削除された → ログインは通常のログイン失敗と同じ表示（401）、申請は未登録の場合と同じ表示（202）にする
- ロック通知メール・再設定メールの送信に失敗した → SPEC-010 の再送・送信失敗の扱いに従う。ログイン・申請の応答には影響しない

## 設計

### ドメインモデル

- [User ドメイン](../domain/user.md) — 既存の `User` 集約に連続ログイン失敗回数 (`failed_login_count`) とロック解除時刻 (`locked_until`) を追加する。ロック判定・加算・自動解除のルールは `docs/domain/user.md` の「アカウントロック」節を参照
- [PasswordResetToken ドメイン](../domain/passwordresettoken.md) — 再設定トークン1件を表す新規集約ルート。`User` 集約とは別集約で、トークンハッシュ・有効期限を持つ
  - `Token`: `crypto/rand` による32バイトのランダム値を base64url（パディングなし）でエンコードした平文トークン。メール本文のリンクに1度だけ埋め込む
  - `TokenHash`: `Token` の SHA-256（16進文字列）。DBにはこちらのみ保存する（[ADR-033](../adr/ADR-033-session-token-hashing.md) と同一パターン）
- [EmailNotification ドメイン](../domain/emailnotification.md) — ロック通知・再設定リンクの送信は、`LoginCommand`・`RequestPasswordResetCommand` が自分のトランザクション内で `emailnotification.New` で集約を生成し、`emailnotification.Repository.Create` で保存して要求する（[SPEC-010](./SPEC-010-email-notification.md)、アウトボックス方式、[ADR-038](../adr/ADR-038-email-async-outbox.md)）。宛先の `User` には `FindByEmail` で取得した `User` を渡す。本仕様で `EmailKind` に以下2つを追加する

| `EmailKind` | 用途 | `TemplateParams` のキー |
|---|---|---|
| `account_locked` | ロック通知メール | `resetRequestUrl`（`WEB_APP_ORIGIN + "/password-reset/request"`。再設定申請画面の完全URLで、トークンは含まない） |
| `password_reset` | 再設定リンクメール | `resetUrl`（`WEB_APP_ORIGIN + "/password-reset#token=" + 平文トークン`。再設定画面の完全URL） |

- メールのURLは、バックエンドの環境変数 `WEB_APP_ORIGIN`（Webアプリのオリジン）を前置して作る。`WEB_APP_ORIGIN` は必須で、スキーム・ホスト（・ポート）だけを書き、末尾に `/` を付けない（例: `https://app.example.com`）。`net/url.Parse` で解釈した結果、スキームが `http`・`https` 以外、ホストが空、userinfo（`user:pass@` の部分）・パス（末尾の `/` だけの場合を含む）・クエリ・フラグメントのいずれかがある場合は、バックエンドの起動時にエラーにする（未設定・空文字もエラーにする）
- Webアプリは、再設定申請画面を `/password-reset/request`、再設定画面を `/password-reset` に置く。ログイン画面の「パスワードを忘れた方」は `/password-reset/request` へ遷移する
- トークンの平文・トークンハッシュ・`TemplateParams` の値はログ・トレース・レスポンスに出さない（[情報取り扱いガイドライン](../guidelines/data-handling-guidelines.md)）

### DB設計

| テーブル | カラム | 型 | 制約 | 備考 |
|---|---|---|---|---|
| users | failed_login_count | INTEGER | NOT NULL, DEFAULT `0`, CHECK (`failed_login_count BETWEEN 0 AND 4`) | 連続ログイン失敗回数。既存ユーザーは DEFAULT `0` で埋める |
| users | locked_until | TIMESTAMPTZ | NULL 許容 | ロック解除時刻。NULL または `now` 以下は未ロック扱い |
| password_reset_tokens | id | UUID | PRIMARY KEY, DEFAULT `uuid_generate_v4()` | 再設定トークンID |
| password_reset_tokens | user_id | UUID | NOT NULL, REFERENCES `users(id)` ON DELETE CASCADE | 対象ユーザー。ユーザー削除でトークンも削除 |
| password_reset_tokens | token_hash | TEXT | NOT NULL, UNIQUE | 平文トークンのSHA-256（[ADR-033](../adr/ADR-033-session-token-hashing.md) と同一パターン）。平文トークンは保存しない |
| password_reset_tokens | expires_at | TIMESTAMPTZ | NOT NULL | 有効期限。`created_at + 30分` を格納する |
| password_reset_tokens | created_at | TIMESTAMPTZ | NOT NULL, DEFAULT `NOW()` | 発行時刻 |
| password_reset_tokens | （チェック制約） | - | CHECK (`expires_at > created_at`) | 有効期限が発行時刻より後であることを保証 |
| password_reset_tokens | （インデックス） | - | `idx_password_reset_tokens_user_id` UNIQUE on (`user_id`) | 1ユーザーにつきトークンを1件に保つ。新規申請時は既存トークンを削除してから保存する |

### API設計

エラーレスポンスの共通構造（`code` / `message` / `details`）は [ADR-013](../adr/ADR-013-api-error-structure.md) を参照。

| メソッド | パス | 認証 | リクエスト | レスポンス | エラー（HTTPステータス） |
|---|---|---|---|---|---|
| POST | /auth/password-reset/requests | 不要 | `email` | 202（ボディなし） | 400 `VALIDATION_ERROR` / 500 `INTERNAL_ERROR` |
| POST | /auth/password-reset | 不要 | `token`, `password` | 204 No Content | 400 `VALIDATION_ERROR` / 410 `GONE` / 500 `INTERNAL_ERROR` |

`POST /auth/login` は既存エンドポイント（[SPEC-001](./SPEC-001-auth.md)）。本仕様で 401 `UNAUTHORIZED` の発生条件に「対象アカウントがロック中」を追加する（レスポンスボディは従来と同一で、ロック中であることをレスポンスから区別させない）。

#### POST /auth/password-reset/requests

再設定申請画面から送信する。登録の有無を区別しないため、登録済みでも未登録でも常に 202 を返す。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| body | email | string | 必須 | RFC 5322 準拠のメールアドレス形式 | 再設定申請のメールアドレス |

##### レスポンス（202 Accepted）

ボディなし。送信は非同期で、送信履歴の `pending` 作成はレスポンスまでに完了する（[SPEC-010](./SPEC-010-email-notification.md)）。

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 400 | VALIDATION_ERROR | - | リクエストボディの JSON デコードに失敗した、または `email` を `net/mail.ParseAddress` で解釈できない |
| 400 | VALIDATION_ERROR | INVALID_FORMAT | `email` は `net/mail.ParseAddress` で解釈できるが、ドメインの形式チェック（`user.NewEmail`）に通らない |
| 500 | INTERNAL_ERROR | - | DB 障害・レスポンスのマーシャリング失敗など内部エラー |

未登録のメールアドレスも、形式が妥当であれば 202 を返す（何もしない）。

#### POST /auth/password-reset

再設定画面から送信する。再設定リンクの検証・パスワード更新・ロック解除・全セッション削除・使用トークンの削除・未使用のメールアドレス変更の確認リンクの削除（[SPEC-014](./SPEC-014-account-management.md)）・2段階目の待ちの状態の削除（[SPEC-016](./SPEC-016-two-factor-authentication.md)）を同一トランザクションで行う（[ADR-024](../adr/ADR-024-transaction-management.md)）。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| body | token | string | 必須 | - | メールリンクから取り出した平文の再設定トークン |
| body | password | string | 必須 | 8〜72 文字、ASCII 印字可能文字（0x20〜0x7E）のみ、英大文字・英小文字・数字・記号を各 1 文字以上 | 新しいパスワード（制約は [SPEC-001](./SPEC-001-auth.md) のサインアップと同一） |

##### レスポンス（204 No Content）

ボディなし。自動ログインはしないため `Set-Cookie: session_id` は付与しない。

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 400 | VALIDATION_ERROR | - | リクエストボディの JSON デコードに失敗した、または `token` が空（空の `password` は `TOO_SHORT`） |
| 400 | VALIDATION_ERROR | TOO_SHORT | `password` が 8 文字未満（空文字を含む） |
| 400 | VALIDATION_ERROR | TOO_LONG | `password` が 72 バイト超 |
| 400 | VALIDATION_ERROR | INVALID_CHARACTER | `password` に ASCII 印字可能範囲外の文字が含まれる |
| 400 | VALIDATION_ERROR | INSUFFICIENT_COMPLEXITY | `password` に英大文字・英小文字・数字・記号のいずれかが含まれない |
| 410 | GONE | - | `token` のハッシュに一致するレコードが存在しない（未発行・新しい申請で削除済み・使用済みで削除済みのいずれか）、または一致したが `expires_at` を過ぎている。4つのケースを区別せず同一の `message` を返す |
| 500 | INTERNAL_ERROR | - | DB 障害・bcrypt 生成失敗・レスポンスのマーシャリング失敗など内部エラー |

`password` の検証は `token` の検証より前に行う。`password` が条件を満たさないときは 400 を返し、トークンはこの試行で無効にしない（「新しいパスワードが条件を満たさない → 再設定リンクは無効にしない」を満たすため）。

#### POST /auth/login（変更点）

[SPEC-001](./SPEC-001-auth.md#post-authlogin) を参照。本仕様では以下だけを追加する。

- 401 `UNAUTHORIZED` の発生条件に「対象アカウントがロック中（`locked_until IS NOT NULL AND locked_until > now`）」と「照合に使ったパスワードハッシュが、users 行をロックして読み直した値と異なる（照合中にパスワードが再設定された）」を追加する
- ロック中・未登録・パスワード不一致・パスワード形式不正・パスワードを持たないアカウント（[SPEC-012](./SPEC-012-sso-login.md)）を区別せず、同じ 401 レスポンスを返す
- ロック中でも bcrypt 照合を1回行い、応答時間で区別できないようにする（[#240](https://github.com/Haya372/ai-trial/issues/240) のタイミング対策と同じ方針）

#### API呼び出しシーケンス

##### ログイン失敗とアカウントロック

登録済みなら現在のハッシュ、未登録・パスワードを持たないアカウント（[SPEC-012](./SPEC-012-sso-login.md)）ならダミーのハッシュで bcrypt 照合を1回行ってから、パスワードを持つ登録済みのアカウントの場合だけ users 行をロックして判定する。

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant UI as ログイン画面
    participant API as /auth/login
    participant UC as LoginCommand
    participant Domain as emailnotification.New
    participant Repo as EmailNotificationRepository
    participant DB

    User->>UI: email, password を入力して送信
    UI->>API: POST /auth/login { email, password }
    API->>UC: Execute(email, password)
    UC->>DB: FindByEmail(email)
    DB-->>UC: User or NotFound
    UC->>UC: bcrypt 照合（未登録・パスワードを持たないアカウントはダミーハッシュ、登録済みは読んだ password_hash。形式不正はダミーハッシュと照合してから不一致として扱う）
    alt 未登録
        Note over UC: users テーブルは更新しない（未登録は数えない）
        UC-->>API: ErrPasswordMismatch
    else 登録済みで password_hash IS NULL（SSOで作成。SPEC-012）
        Note over UC: users テーブルは更新しない（パスワードを持たないアカウントの失敗は数えない）
        UC-->>API: ErrPasswordMismatch
    else 登録済みでパスワードあり
        UC->>DB: BEGIN
        UC->>DB: SELECT password_hash, failed_login_count, locked_until FROM users WHERE id=? FOR UPDATE
        DB-->>UC: 現在の値（0行の場合あり）
        alt users 行がない（FindByEmail の後にユーザーが削除された）、ロック中（locked_until > NOW）、または password_hash が照合に使った値と異なる
            Note over UC,DB: 失敗回数・ロック・通知メールのいずれも変更しない
            UC->>DB: COMMIT
            UC-->>API: ErrPasswordMismatch
        else BEGIN 前の bcrypt 照合で不一致
            Note over UC,DB: 失敗回数を1加算する。加算後の失敗回数が5以上なら、<br/>locked_until = NOW + 15分、failed_login_count = 0 を設定する（ロックする）
            UC->>DB: UPDATE users SET failed_login_count=…, locked_until=… WHERE id=?
            alt このリクエストでロックした
                UC->>Domain: New(id, FindByEmail の User, account_locked, {resetRequestUrl}, TemplateRegistry, now)
                Domain-->>UC: EmailNotification(pending)
                UC->>Repo: Create(EmailNotification)
                Repo->>DB: INSERT email_notifications（pending, kind=account_locked）
            end
            UC->>DB: COMMIT
            UC-->>API: ErrPasswordMismatch
        else BEGIN 前の bcrypt 照合で一致
            UC->>DB: UPDATE users SET failed_login_count=0, locked_until=NULL WHERE id=?
            UC->>DB: INSERT sessions（user_id, token_hash, expires_at）
            UC->>DB: COMMIT
            UC-->>API: AuthOutput{User, SessionToken}
        end
    end
    alt 401
        API-->>UI: 401 { code: "UNAUTHORIZED", message: "..." }
        UI->>User: 共通のエラーメッセージ
    else 200
        API-->>UI: 200 { status: "logged_in", id, email, displayName } + Set-Cookie: session_id（2要素認証が有効なアカウントは SPEC-016 の2段階）
        UI->>User: カレンダー画面へ遷移
    end
```

##### パスワード再設定の申請

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant UI as 再設定申請画面
    participant API as /auth/password-reset/requests
    participant UC as RequestPasswordResetCommand
    participant Domain as emailnotification.New
    participant Repo as EmailNotificationRepository
    participant DB

    User->>UI: email を入力して送信
    UI->>API: POST /auth/password-reset/requests { email }
    API->>UC: Execute(email)
    UC->>DB: FindByEmail(email)
    alt 未登録
        Note over UC,DB: 何もしない（登録の有無を応答で区別しない）
    else 登録済み
        UC->>DB: BEGIN
        UC->>DB: SELECT id FROM users WHERE id=? FOR UPDATE（同じアカウントへの同時の申請を直列化）
        alt users 行がない（FindByEmail の後にユーザーが削除された）
            UC->>DB: ROLLBACK
            Note over UC,DB: 未登録と同じく何もしない
        else users 行がある
            UC->>DB: DELETE FROM password_reset_tokens WHERE user_id=?（既存の未使用トークンを無効化）
            UC->>UC: Token = base64url(crypto/rand.Read(32)); TokenHash = sha256(Token)
            UC->>DB: INSERT password_reset_tokens (user_id, token_hash, expires_at=NOW+30min)
            UC->>Domain: New(id, FindByEmail の User, password_reset, {resetUrl = WEB_APP_ORIGIN + "/password-reset#token=" + Token}, TemplateRegistry, now)
            Domain-->>UC: EmailNotification(pending)
            UC->>Repo: Create(EmailNotification)
            Repo->>DB: INSERT email_notifications (pending, kind=password_reset, …)
            UC->>DB: COMMIT
        end
    end
    API-->>UI: 202 Accepted（ボディなし）
    UI->>User: 「登録済みのメールアドレスであれば…」を表示
```

##### パスワードの再設定

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant Mail as 受信メール
    participant UI as 再設定画面
    participant API as /auth/password-reset
    participant UC as ResetPasswordCommand
    participant DB

    User->>Mail: 再設定メールを開いてリンクをクリック
    Mail->>UI: GET WEB_APP_ORIGIN/password-reset#token=<token>
    Note over UI: URLフラグメントから token を取り出してメモリに保持し、history.replaceState で URL から #token=... を消す
    User->>UI: 新しいパスワードを入力して送信
    UI->>API: POST /auth/password-reset { token, password }
    API->>UC: Execute(token, password)
    UC->>UC: password の形式を検証（不正なら 400 VALIDATION_ERROR）
    UC->>DB: SELECT user_id FROM password_reset_tokens WHERE token_hash = sha256(token)
    alt 存在しない
        API-->>UI: 410 { code: "GONE", message: "..." }
    else 存在する
        UC->>UC: newHash = bcrypt(password)（行ロックを持つ前に計算する）
        UC->>DB: BEGIN
        UC->>DB: SELECT id FROM users WHERE id=user_id FOR UPDATE（users 行を先にロックする）
        UC->>DB: SELECT id, expires_at FROM password_reset_tokens WHERE token_hash = sha256(token) FOR UPDATE
        Note over UC,DB: 同じトークンでの同時送信・同時の申請は行ロックで直列化され、後続は削除済みのため 410 になる
        alt users 行がない（トークンの照会の後にユーザーが削除された）、トークンが存在しない、または expires_at <= NOW
            UC->>DB: ROLLBACK
            API-->>UI: 410 { code: "GONE", message: "..." }
        else 有効
            UC->>DB: UPDATE users SET password_hash=newHash,<br/>failed_login_count=0, locked_until=NULL WHERE id=user_id
            UC->>DB: DELETE FROM sessions WHERE user_id=?（全端末のセッションを削除）
            UC->>DB: DELETE FROM email_change_requests WHERE user_id=?（未使用のメールアドレス変更の確認リンクを無効化。SPEC-014）
            UC->>DB: DELETE FROM two_factor_challenges WHERE user_id=?（2段階目の待ちの状態を削除。SPEC-016）
            UC->>DB: DELETE FROM password_reset_tokens WHERE id=?（使用済みトークンを削除）
            UC->>DB: COMMIT
            API-->>UI: 204 No Content
        end
    end
    UI->>User: 410 なら「リンクが無効です」を表示し再申請を促す、204 なら「パスワードを再設定しました」を表示しログイン画面へ遷移
```
