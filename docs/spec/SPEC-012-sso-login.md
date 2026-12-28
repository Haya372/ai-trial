# SSOログイン 仕様書

- 作成日: 2026-11-30
- 更新日: 2026-12-28（実装に合わせて、連携画面を開いたときの取得の失敗の表示と、`sso_authorizations` の行を削除する条件を修正）、2026-12-24（[SPEC-015](./SPEC-015-free-busy-sharing.md) により、IdPのキャンセル・エラーでログイン画面へ戻る場合の遷移先を参照として追記し、`redirect` を保存する画面にサインアップ画面を加えた）、2026-12-20（[SPEC-015](./SPEC-015-free-busy-sharing.md) により、`status = "logged_in"`・`status = "registered"` の遷移先を `redirect` に従う場合を参照として追記）、2026-12-20（[SPEC-016](./SPEC-016-two-factor-authentication.md) により、2要素認証が有効なアカウントの連携画面での認証コードの入力と表示、SSOで発行したセッションの発行方法の記録を追記）、2026-12-07（[SPEC-014](./SPEC-014-account-management.md) により、本人確認用（`purpose = reauth`）の認可リクエストと、callback の本人確認の分岐、`IdentityProvider` ポートの `auth_time` と認可URLのオプションを追加。計測の `provider` ラベルに入る値を明記）
- ステータス: 承認済

## PRD参照

- PRD: PRD-012 SSOログイン（`docs/prd/PRD-012-sso-login.md`）
- Issue: #462

## 対象機能

外部IdPのアカウントでアカウント登録・ログインする機能と、メールアドレス + パスワードで登録済みのアカウントに、既存パスワードでの本人確認のうえIdPアカウントを連携する機能。IdPとはOpenID Connect（認可コードフロー + PKCE）でやり取りし、本仕様の範囲ではmockのIdPだけに接続する。
振る舞いが関わる他の仕様書: [SPEC-001 ユーザー認証](./SPEC-001-auth.md)（ログイン・サインアップ画面、セッション）、[SPEC-011 アカウントロック・パスワードリセット](./SPEC-011-account-lock-password-reset.md)（失敗回数・ロック・パスワード再設定）。

## 詳細仕様

### 基本フロー

#### SSOでのログイン開始

1. ログイン画面（`/login`）とアカウント登録画面（`/signup`）のフォームの下に、区切り線「または」と「SSOでログイン」ボタンを表示する
2. ユーザーが「SSOでログイン」をクリックすると、ボタンを無効にして「IdPへ移動しています…」を表示し、認可リクエストの作成を要求する。要求する前に、本人確認（[SPEC-014](./SPEC-014-account-management.md)）で `sessionStorage` に保存した用途と操作の種類を削除する
3. サーバーは `state`・`nonce`・PKCEの `code_verifier` を生成して保存し、`state` をHTTP-Only Cookieに設定して、IdPの認可エンドポイントのURLを返す
4. 画面はIdPの認可エンドポイントのURLへページ遷移する

#### IdPからの戻り（共通）

1. IdPは認証後、Webアプリの `/sso/callback` に `code` と `state`（キャンセル時は `error` と `state`）を付けてリダイレクトする
2. `/sso/callback` 画面は「ログインしています…」を表示し、URLからクエリを読み取った直後に `history.replaceState` でURLからクエリを消す。読み取ったクエリは画面が表示されている間保持し、サーバーへの送信は1回の表示につき1回だけ行う（画面の処理が2回実行されても、クエリを消した後のURLを見てログイン画面へ遷移しない）
3. `error` がある場合は、サーバーには送らず、下記「IdPでのキャンセル・エラー」に進む
4. `code` と `state` をサーバーに送る。サーバーは `state` をCookieの値・保存した認可リクエストと照合し、`code` を `code_verifier` とともにIdPのトークンエンドポイントで交換し、IDトークンを検証する
5. IDトークンの `sub`（IdPでのアカウントID）とIdPの組で連携済みのアカウントを探す。連携済みなら「連携済みのアカウントでのSSOログイン」に進む（`email_verified`・`email` は確認しない）
6. 未連携なら、IDトークンの `email_verified` が `true` でなければ受け付けない。次に、IDトークンの `email` の形式を確認する（下記「エッジケース」。両方に当てはまる場合は `email_verified` のエラーにする）。どちらも満たせば「SSOでのアカウント登録」または「登録済みアカウントへの連携」に進む

#### 連携済みのアカウントでのSSOログイン

1. IdPとIdPアカウントIDの組が連携済みの場合、そのアカウントのセッションを発行してHTTP-Only Cookieに保存する
2. カレンダー画面（`/`）へ遷移する。ログイン画面またはサインアップ画面の `redirect` を `sessionStorage` に保存してSSOでのログインを始めた場合の遷移先と、保存した値の削除は [SPEC-015](./SPEC-015-free-busy-sharing.md) の「未ログインでの閲覧」に従う

#### SSOでのアカウント登録

1. IdPアカウントが未連携で、IDトークンのメールアドレスがどのアカウントにも登録されていない場合、パスワードを持たないアカウントを作成する
2. 表示名はIDトークンの `name` クレームの前後の空白を除去した値とする。空・未提供・50文字超の場合は、メールアドレスの `@` より前のローカルパートとする（SPEC-001 の表示名の扱いに合わせる）。ローカルパートが50文字を超える場合は、先頭50文字に切り詰める（表示名の上限50文字を守るため）
3. 作成したアカウントにIdPアカウントを連携し、セッションを発行してHTTP-Only Cookieに保存する
4. 1〜3は1つのトランザクションで行う
5. カレンダー画面（`/`）へ遷移する。ログイン画面またはサインアップ画面の `redirect` を `sessionStorage` に保存してSSOを始めた場合の遷移先は [SPEC-015](./SPEC-015-free-busy-sharing.md) の「未ログインでの閲覧」に従う

#### 登録済みアカウントへの連携

1. IdPアカウントが未連携で、IDトークンのメールアドレスが、パスワードを持つアカウントとして登録済みの場合、連携待ちの状態を保存し、連携用のトークンをHTTP-Only Cookieに設定する
2. 画面は連携画面（`/sso/link`）へ遷移する
3. 連携画面は表示時（再読み込みを含む）に、連携待ちの状態とメールアドレスをサーバーから取得し、見出し「既存のアカウントと連携」、本文「{メールアドレス} のアカウントがすでに登録されています。このアカウントのパスワードを入力すると、IdPのアカウントを連携してログインします。」、パスワード入力欄、「連携してログイン」ボタン、「キャンセル」リンクを表示する。連携先のアカウントの2要素認証が有効な場合の認証コード入力欄は [SPEC-016](./SPEC-016-two-factor-authentication.md) の「登録済みアカウントへの連携」を参照する
4. ユーザーがパスワードを入力して「連携してログイン」をクリックすると、サーバーは SPEC-011 のログインと同じく users 行をロックして、ロック状態とパスワードを確認する
5. ロック中でなくパスワードが一致した場合、IdPアカウントを連携し、失敗回数を0に戻し、連携待ちの状態を削除し、セッションを発行する。これらは1つのトランザクションで行う
6. カレンダー画面（`/`）へ遷移し、既存の予定を表示する
7. パスワードが一致しない場合は、SPEC-011 の「ログイン失敗とアカウントロック」と同じく失敗回数を加算し（5回でロック・ロック通知メールの送信を要求する）、パスワード入力欄の下に「パスワードが正しくありません」を表示する。入力したパスワードは消し、連携待ちの状態は有効期限まで残す。連携先のアカウントの2要素認証が有効な場合は、パスワードまたはコードの誤りで1回加算し、「パスワードまたはコードが正しくありません」を表示する（[SPEC-016](./SPEC-016-two-factor-authentication.md)）
8. 「キャンセル」をクリックすると、連携待ちの状態を削除してログイン画面（`/login`）へ遷移する

#### IdPでのキャンセル・エラー

1. `/sso/callback` に `error=access_denied` が付いている場合（ユーザーがIdPで認証をキャンセルした）、メッセージを出さずにログイン画面（`/login`）へ遷移する。ログイン画面またはサインアップ画面の `redirect` を `sessionStorage` に保存してSSOを始めた場合の遷移先は [SPEC-015](./SPEC-015-free-busy-sharing.md) の「未ログインでの閲覧」に従う（2も同じ）
2. それ以外の `error` が付いている場合、またはサーバーへの送信がエラーになった場合は、ログイン画面（`/login`）へ遷移し、フォームの上にエラーごとのメッセージ（下記「エッジケース」）を表示する。メッセージの種類は画面遷移時の状態として渡し、URLには含めない（再読み込みしたらメッセージは消える）

#### メールアドレス + パスワードでのログイン（SPEC-001・SPEC-011 のログインを変更する）

1. ログインに失敗したときの表示を「メールアドレスまたはパスワードが正しくありません。SSOで登録した場合は「SSOでログイン」をお使いください。」に変更する。パスワードの不一致・未登録のメールアドレス・ロック中・パスワードを持たないアカウントのどれでも同じ表示にする
2. 連携済みのアカウントは、パスワードを持つ限り、これまでどおりメールアドレス + パスワードでログインできる

#### パスワードを持たないアカウントのパスワード再設定（SPEC-011 の再設定を適用する）

1. SSOで作成したアカウントでも、SPEC-011 の再設定の申請・再設定をそのまま行える
2. 再設定するとパスワードが設定され、以降はSSOとメールアドレス + パスワードのどちらでもログインできる。IdPアカウントの連携は維持する

### 制約条件

#### IdPとの認証

- IdPとはOpenID Connectの認可コードフローで、PKCE（`S256`）を使ってやり取りする。要求するスコープは `openid email profile`
- 受け付けるIDトークンは、署名がIdPの公開鍵（JWKS）で検証でき、`iss` がIdPの発行者、`aud` が本サービスのクライアントID、`exp` が現在時刻より後、`nonce` が認可リクエストで生成した値と一致するものだけとする
- 未連携のIdPアカウントでアカウントを登録・連携するときは、IdP側でメールアドレスが確認済み（`email_verified` が `true`）のIdPアカウントだけを受け付ける（PRDの制約。メールアドレスでアカウントを結び付けるため）。クレームがない場合も確認済みでないものとして扱う
- 連携済みのIdPアカウントでのログインでは、`email_verified` と `email` の形式を確認しない（連携済みのアカウントはメールアドレスではなく `sub` で特定するため。IdP側でメールアドレスを変え、新しいアドレスが未確認でもログインできる）
- IDトークンの `email` は、SPEC-001 のメールアドレスと同じ形式チェック（`user.NewEmail`）に通るものだけを受け付ける
- アカウントの識別には、メールアドレスではなく、IdPとIdPアカウントID（`sub`）の組を使う。連携後にIdP側でメールアドレスが変わっても、連携済みのアカウントにログインする
- 未連携のIdPアカウントのメールアドレスが登録済みかどうかは、大文字・小文字を区別せずに比較して判定する（IdPが返すメールアドレスの大文字・小文字は、登録時の入力と一致するとは限らないため）。SSOで作成するアカウントのメールアドレスは、IDトークンの `email` をそのまま保存する
- 1つのアカウントに連携できるIdPアカウントは、IdPごとに1つまでとする。1つのIdPアカウントは1つのアカウントにだけ連携できる
- 認可リクエスト（`state`・`nonce`・`code_verifier`）の有効期限は作成から10分とし、1回使ったら無効にする
- `state` は、認可リクエストを作成したブラウザのCookieの値と一致する場合だけ受け付ける（ログインCSRFを防ぐため）
- 認可リクエストの作成は、同一IPアドレスから直近10分間で30回までとする（認証なしで呼べる作成のたびにDBへ1行書き込むため、行が際限なく増えるのを防ぐ）。上限に達したら、「SSOでログイン」のクリック時と同じく、ボタンを有効に戻してフォームの上に「SSOでのログインを開始できませんでした。しばらくしてからもう一度お試しください。」を表示する
- IdPから戻った送信の処理のうち、IdPとのやり取り（ディスカバリ・JWKSの取得・トークンエンドポイントへのリクエスト・IDトークンの検証）は、合わせて2秒以内に終える。2秒を過ぎたら、その送信をIdPのエラーとして扱う
- IdPへのHTTP通信は1回ごとにも2秒でタイムアウトさせる。送信の処理とは別に行われる取得（JWKSの取得し直しなど）も対象にする（応答しないIdPへの通信が残り続け、以後の送信がすべて失敗するのを防ぐため）。実現方法は [ADR-043](../adr/ADR-043-oidc-identity-provider-abstraction.md) に従う
- ディスカバリの結果とJWKSはIdPごとにキャッシュし、IDトークンの `kid` がキャッシュにない場合だけ取得し直す（非機能要件の3秒以内を満たすため）

#### 連携

- 連携待ちの状態の有効期限は作成から10分とする。期限内なら、パスワードの誤入力後も同じ連携待ちの状態で再入力できる
- 連携時のパスワードの誤入力は、SPEC-011 の失敗回数に加算する（PRDの制約）。加算・ロック・ロック通知メールの扱いは SPEC-011 の「ログイン失敗とアカウントロック」と同じにする
- ロック中のアカウントでの連携時の本人確認は、SPEC-011 の「ロック中のログイン」と同じく、パスワードの照合は行うが一致しても連携せず、失敗回数の加算・ロックの延長・ロック通知メールの送信は行わない
- 連携時の本人確認でのロック中・パスワード不一致は、どちらも「パスワードが正しくありません」と表示し、区別しない（SPEC-011 の表示の方針に合わせる）。連携先のアカウントの2要素認証が有効な場合は、ロック中・パスワードの誤り・コードの誤りを「パスワードまたはコードが正しくありません」と表示する（[SPEC-016](./SPEC-016-two-factor-authentication.md)）
- 連携待ちの状態は、1つのアカウントにつき1件だけ保持する。新しく連携待ちになったら、同じアカウントの古い連携待ちの状態を削除する

#### パスワードを持たないアカウント

- SSOで作成したアカウントはパスワードを持たない。メールアドレス + パスワードでのログインでは、ダミーのハッシュと照合してから不一致として扱う（SPEC-011 のタイミング対策と同じ方針）
- パスワードを持たないアカウントへのメールアドレス + パスワードでのログイン失敗は、失敗回数に加算しない（一致するパスワードが存在せず、推測の対象にならないため）
- パスワードを持たないアカウントへのメールアドレス + パスワードでのログインでは、users 行をロックしない（失敗回数・ロックを変えず、セッションも発行しないため。SPEC-011 の行ロックの規則の例外）。照合中に再設定でパスワードが設定された場合も不一致として扱い、再試行で新しいパスワードでのログインになる

#### セッションとアカウントロック

- SSOでのログイン・登録・連携で発行するセッションは、SPEC-001 のセッションと同じ（有効期限30日、HTTP-Only Cookie）
- 連携済みのアカウントへのSSOログインは、アカウントロック中でも受け付け、失敗回数・ロック解除時刻を変更しない（ロックはパスワードの推測を防ぐためのもので、IdPでの認証には関係しないため）

#### 計測

- IdPから戻った送信の結果（連携済みでのログイン・登録・連携画面の表示・各エラー）ごとに件数を記録する。成功指標の「IdPでの認証に成功して戻ったリクエスト」は `error` を付けずに戻ってサーバーに送られた件数、「完了」はそのうちログイン・登録・連携画面の表示になった件数とする
- IdPから戻った送信をサーバーが受けてから応答するまでの処理時間を記録する（非機能要件の確認のため）。3秒のうち2秒をこの処理の上限の目安とし、残りを画面の遷移・カレンダーの表示に充てる。ブラウザ側の時間は計測しない

#### mockのIdP

- mockのIdPは、OpenID Connectのディスカバリ（`/.well-known/openid-configuration`）・認可・トークン・JWKSのエンドポイントを持つ独立したサービスとして、ローカル開発とE2Eテストで起動する。本番環境では使わない
- 認可エンドポイントの画面には、メールアドレス・表示名の入力欄、「メールアドレス確認済み」チェックボックス（初期値はオン）、「ログイン」「キャンセル」ボタンを表示する。「ログイン」は入力値をクレームにしたIDトークンを発行できる認可コード付きで、「キャンセル」は `error=access_denied` 付きでリダイレクトする
- mockのIdPが発行する `sub` は、入力したメールアドレスを小文字にした値のSHA-256（16進文字列）とする（同じメールアドレスでは常に同じIdPアカウントになるため）
- IDトークンは RS256 で署名する（go-oidc が既定で受け付ける署名方式のため）。署名鍵は起動時に生成し、JWKSで公開鍵を返す
- mockのIdPの発行者（`iss`）は、ブラウザとバックエンドの両方が同じURLで到達できる値にする（バックエンドはディスカバリで得た発行者を設定値と照合し、ブラウザは認可エンドポイントへ遷移するため）
- mockのIdPは、バックエンドの設定で mock を有効にした場合だけ IdPとして登録する。本番環境では mock を有効にしない

### エッジケース・境界値

以下で「ログイン画面へ遷移する」「ログイン画面に〜を表示する」とした場合、ログイン画面またはサインアップ画面の `redirect` を `sessionStorage` に保存してSSOを始めていたときの遷移先は [SPEC-015](./SPEC-015-free-busy-sharing.md) の「未ログインでの閲覧」に従う。

- IdPで認証をキャンセルした（`error=access_denied`）→ メッセージを出さずにログイン画面へ遷移する
- IdPが `access_denied` 以外の `error` を返した → ログイン画面に「SSOでのログインに失敗しました。もう一度お試しください。」を表示する
- 連携済みのIdPアカウントで、IDトークンの `email_verified` が `true` でない、または `email` が形式チェックに通らない（IdP側でメールアドレスを変えた直後など）→ 連携済みのアカウントにログインする
- 未連携のIdPアカウントで `email_verified` が `true` でない → アカウントを作成・連携せず、ログイン画面に「IdPでメールアドレスが確認されていないため、SSOでログインできません。」を表示する
- 未連携のIdPアカウントで、IDトークンのメールアドレスが形式チェックに通らない → アカウントを作成・連携せず、ログイン画面に「SSOでのログインに失敗しました。もう一度お試しください。」を表示する
- `state` がCookieの値と一致しない・Cookieがない・認可リクエストが見つからない・10分を過ぎた・使用済み・別のIdP向けに作った認可リクエスト（パスの `{provider}` と一致しない）→ ログイン画面に「SSOでのログインの有効期限が切れました。もう一度お試しください。」を表示する
- 認可リクエストからちょうど10分経過した時点の送信 → 期限切れとして扱う
- IdPのトークンエンドポイントがエラーを返した・IdPとのやり取りが2秒以内に終わらない、またはIDトークンの検証に失敗した → ログイン画面に「SSOでのログインに失敗しました。もう一度お試しください。」を表示する
- `/sso/callback` を再読み込みした、またはブラウザの戻るで再表示した → URLからクエリを消しているため、サーバーには送らずログイン画面へ遷移する
- 2つのタブで続けて「SSOでログイン」をクリックした → Cookie `sso_state` は後のタブの値で上書きされる。先のタブでIdPから戻ると「SSOでのログインの有効期限が切れました。もう一度お試しください。」を表示し、後のタブは通常どおり進む（ブラウザごとに進行中のSSOは1つだけとするため）
- IDトークンの `name` クレームがちょうど50文字 → そのまま表示名にする。51文字以上 → メールアドレスのローカルパートを表示名にする
- `name` クレームが使えず、メールアドレスのローカルパートが51文字以上（ローカルパートは最大64文字）→ ローカルパートの先頭50文字を表示名にする
- IDトークンのメールアドレスが、登録済みのメールアドレスと大文字・小文字だけ異なる（例: 登録は `alice@example.com`、IdPは `Alice@Example.com`）→ 登録済みとして扱い、パスワードを持つアカウントなら連携画面へ進む
- 大文字・小文字を区別せずに比較すると、IDトークンのメールアドレスに一致するアカウントが2件以上ある → 連携・作成せず、ログイン画面に「このメールアドレスのアカウントには、別の方法でログインしてください。」を表示する（どのアカウントに連携するかを決められないため）
- IdPアカウントが未連携で、同じメールアドレスのアカウントがパスワードを持たない（別のIdPで作成した）→ 連携せず、ログイン画面に「このメールアドレスのアカウントには、別の方法でログインしてください。」を表示する（IdPアカウントの付け替えはPRDの非目標）
- IdPアカウントが未連携で、同じメールアドレスのアカウントに、同じIdPの別のIdPアカウントが連携済み → 上と同じ表示にする
- 未登録のメールアドレス（大文字・小文字だけ異なるものを含む）でのSSO登録が同時に2件処理された → 同じメールアドレスの処理は1件ずつ順に行い、後の処理は先の処理が登録した後の状態で判定する。同じIdPアカウントなら連携済みとしてログインし、別のIdPアカウントなら、先に作られたアカウントはパスワードを持たないため「このメールアドレスのアカウントには、別の方法でログインしてください。」を表示する
- SSOでの登録と同時に、パスワードでのサインアップ（SPEC-001）で同じメールアドレスが登録された、または同じIdPアカウントが別のメールアドレスの処理で連携された → 「SSOでのログインに失敗しました。もう一度お試しください。」を表示する。再試行すると、そのときの状態で判定し直す
- ログイン済みの状態でSSOでログインした → 新しいセッションを発行して、Cookieを置き換える。以前のセッションは有効期限まで残る
- 連携画面でパスワードを空のまま「連携してログイン」をクリックした → サーバーに送らず、パスワード入力欄の下に「パスワードを入力してください」を表示する
- 連携画面で5回目の誤入力をした → アカウントをロックし（SPEC-011）、「パスワードが正しくありません」を表示する。ロック中は正しいパスワードでも連携できず、同じ表示にする（2要素認証が有効な場合の表示は [SPEC-016](./SPEC-016-two-factor-authentication.md)）
- 連携画面を開いたまま10分を過ぎて送信した、または別タブで連携・キャンセルが済んでいた → 「連携の有効期限が切れました。もう一度「SSOでログイン」からやり直してください。」を表示し、「ログイン画面へ戻る」リンクを表示する
- 連携画面を再読み込みした → 連携待ちの状態が有効なら、同じ表示（メールアドレスを含む）を出す。無効なら上と同じ期限切れの表示にする
- 連携画面を開いたまま、別の端末でそのアカウントのパスワードが再設定された → 新しいパスワードで連携できる。旧パスワードでは「パスワードが正しくありません」を表示する
- 連携画面を開いたまま、そのアカウントが削除された → 期限切れと同じ表示にする
- 連携待ちの状態がある間に、同じアカウントへ同じIdPアカウントで別途SSOログインし直した → 古い連携待ちの状態を削除し、新しい連携待ちの状態で連携画面を表示する
- 連携済みのアカウントでアカウントロック中にSSOでログインした → ログインでき、ロック状態は変えない
- パスワードを持たないアカウントにメールアドレス + パスワードでログインした → 通常のログイン失敗と同じ表示（SSOの案内を含む）にし、失敗回数は加算しない
- パスワードを持たないアカウントでパスワード再設定を申請した → 登録済みのアカウントとして再設定メールを送る（SPEC-011）
- APIが500を返した・通信に失敗した（`/sso/callback`）→ ログイン画面に「SSOでのログインに失敗しました。もう一度お試しください。」を表示する
- APIが500を返した・通信に失敗した（連携画面の送信時、表示中の連携画面での再取得時）→ パスワード入力欄の下に「通信に失敗しました。もう一度お試しください。」を表示し、入力したパスワードを保持する
- 連携画面を開いたときの連携待ちの状態の取得（`GET /auth/sso/links/current`）で、APIが500を返した・通信に失敗した → フォームを表示せず、「通信に失敗しました。もう一度お試しください。」を表示する
- APIが502・500を返した・通信に失敗した（「SSOでログイン」のクリック時）→ ボタンを有効に戻し、フォームの上に「SSOでのログインを開始できませんでした。もう一度お試しください。」を表示する。ログイン・登録フォームの入力値は保持する

## 設計

### ドメインモデル

- [User ドメイン](../domain/user.md) — 既存の `User` 集約を変更する。パスワードを持たないSSO作成アカウントを扱えるよう、`PasswordHash` を省略可能（空文字相当）にし、集約の生成に以下を追加する
  - `NewWithoutPassword(id, email, displayName)`: パスワードを持たないアカウントを生成するコンストラクタ。`User` 作成経路で `Password` 値オブジェクトを使わないのは本経路だけで、他の経路では引き続き `Password` を必須にする（コンパイル時に区別できるようにする）
  - `HasPassword() bool`: `password_hash` が空かどうかを判定する。`ComparePassword` は `HasPassword()` が `false` のときは常に `ErrPasswordMismatch` を返す（ダミーハッシュ比較は呼び出し元で行う）
  - `RecordLoginFailure(now)` は `HasPassword()` が `false` のときは加算しない（詳細仕様「パスワードを持たないアカウントへのメールアドレス + パスワードでのログイン失敗は、失敗回数に加算しない」）
  - `locked_until` を保持しないアカウントの判定は変わらない（SPEC-011 と同じ）
- [UserIdentity ドメイン](../domain/useridentity.md)（新規） — 1件のIdPアカウント連携を表す集約ルート。`User` 集約とは別集約（[ADR-001](../adr/ADR-001-clean-architecture.md) の集約境界の方針に沿う）。`ID`・`UserID`・`Provider`・`Subject`・`CreatedAt` を持つ。不変条件は (`Provider`, `Subject`) が一意、(`UserID`, `Provider`) が一意
- [SSOAuthorization ドメイン](../domain/ssoauthorization.md)（新規） — 認可リクエスト1件を表す集約ルート。`StateHash`・`Provider`・`CodeVerifier`・`Nonce`・`ExpiresAt`・`CreatedAt` を持つ
  - `State`: `crypto/rand` による32バイトのランダム値を base64url（パディングなし）でエンコードした平文。Cookie `sso_state` にのみ載せ、DBには保存しない
  - `StateHash`: `State` の SHA-256（16進文字列）。DBにはこちらのみ保存する（[ADR-033](../adr/ADR-033-session-token-hashing.md) と同一パターン）
  - `CodeVerifier`: PKCE（`S256`）用のランダム文字列（RFC 7636 の `code_verifier` 文字集合、長さ43〜128。生成方法は [ADR-043](../adr/ADR-043-oidc-identity-provider-abstraction.md)）。平文でDBに保存する（IdPでのコード交換にそのまま使うため）
  - `Nonce`: Idトークンのリプレイ防止用のランダム文字列。平文でDBに保存する（IDトークンの `nonce` クレームと照合するため）
  - 不変条件: `ExpiresAt = CreatedAt + 10分`、`StateHash` は一意、1回使ったら削除（one-shot）
- [SSOLinkRequest ドメイン](../domain/ssolinkrequest.md)（新規） — 連携待ちの状態1件を表す集約ルート。`TokenHash`・`UserID`・`Provider`・`Subject`・`Email`・`ExpiresAt`・`CreatedAt` を持つ
  - `Token`: 32バイトランダムの base64url 平文。Cookie `sso_link` にのみ載せ、DBには保存しない
  - `TokenHash`: `Token` の SHA-256（16進文字列）。DBにはこちらのみ保存する（[ADR-033](../adr/ADR-033-session-token-hashing.md) と同一パターン）
  - 不変条件: `ExpiresAt = CreatedAt + 10分`、`TokenHash` は一意、(`UserID`) は一意（1アカウントにつき1件、詳細仕様「連携待ちの状態は、1つのアカウントにつき1件だけ保持する」）
- `IdentityProvider` ポート（`usecase/sso/` に定義）（新規） — IdPごとの差分を吸収するためのインターフェース。以下の2メソッドを持つ
  - `BuildAuthorizationURL(ctx, state, nonce, codeVerifier, opts) (string, error)`: IdPの認可エンドポイントURLを組み立てる。`opts` は本人確認（[SPEC-014](./SPEC-014-account-management.md#post-authssoproviderauthorizations)）で `prompt=login`・`max_age=0` を付けるためのもので、本仕様のログインでは何も付けない。そのIdPを初めて使うときはディスカバリを行うため、`ctx` の期限（2秒）とHTTP通信の上限で打ち切る。`code_challenge`（`S256`）は実装が `codeVerifier` から導出する
  - `ExchangeCode(ctx, code, codeVerifier, expectedNonce) (IdPClaims, error)`: トークンエンドポイントで `code` を交換し、IDトークンを署名・`iss`・`aud`・`exp`・`nonce` で検証して、`IdPClaims{Subject, Email, EmailVerified, Name, AuthTime}` を返す。`AuthTime` はIDトークンの `auth_time`（ない場合は値なし）で、本人確認（[SPEC-014](./SPEC-014-account-management.md#post-authssoprovidercallback)）だけが使い、本仕様のログインでは使わない
  - ユースケースは、`provider` から `IdentityProvider` の実装を引くレジストリ（`IdentityProviderRegistry.Get(provider) (IdentityProvider, error)`、未登録の `provider` はエラー）を受け取り、取得した実装だけを使う。ポートのメソッドは `provider` を引数に取らない
  - 具体実装は `golang.org/x/oauth2` と `go-oidc` を使った汎用OIDCクライアントとし、IdPごとの設定（issuer・client_id・client_secret・redirect_uri）を環境変数・設定ファイルから読む。この抽象化によりIdPを追加するときにアカウント作成・連携・ログインのユースケースは変更不要になる（Issue #462 の受け入れ条件）
  - プロトコル選定（OIDC + PKCE `S256`）と `IdentityProvider` の抽象化は [ADR-043](../adr/ADR-043-oidc-identity-provider-abstraction.md)
- [EmailNotification ドメイン](../domain/emailnotification.md) — 連携画面でのパスワード誤入力による5回目のロックは、SPEC-011 の `LoginCommand` と同じく `EmailKind = account_locked` の送信要求を同一トランザクションで行う（追加の `EmailKind` は定義しない）

### DB設計

| テーブル | カラム | 型 | 制約 | 備考 |
|---|---|---|---|---|
| users | （インデックス） | - | `idx_users_lower_email` on (`lower(email)`) | SSOでの登録済み判定（大文字・小文字を区別しない比較）に使う。既存データに大文字・小文字だけ異なるメールアドレスがありうるため UNIQUE にしない。SSOでの同時の登録は advisory lock で直列化する（API設計の `POST /auth/sso/{provider}/callback` を参照） |
| users | password_hash | TEXT | NULL 許容へ変更、CHECK (`password_hash IS NULL OR password_hash <> ''`) | SSOで作成したアカウントは NULL。既存アカウントは NOT NULL だった値をそのまま保持する |
| user_identities | id | UUID | PRIMARY KEY, DEFAULT `uuid_generate_v4()` | 行識別子 |
| user_identities | user_id | UUID | NOT NULL, REFERENCES `users(id)` ON DELETE CASCADE | ユーザー削除で連携も削除 |
| user_identities | provider | TEXT | NOT NULL | IdP識別子（例: `mock`）。値の検証はアプリケーション層で行う（下記） |
| user_identities | subject | TEXT | NOT NULL | IdPでのアカウントID（IDトークンの `sub`） |
| user_identities | created_at | TIMESTAMPTZ | NOT NULL, DEFAULT `NOW()` | 連携日時 |
| user_identities | （インデックス） | - | `idx_user_identities_provider_subject` UNIQUE on (`provider`, `subject`) | 1つのIdPアカウントは1つのアカウントにだけ連携できる（詳細仕様）。callback時の連携済み検索に使う |
| user_identities | （インデックス） | - | `idx_user_identities_user_id_provider` UNIQUE on (`user_id`, `provider`) | 1つのアカウントに連携できるIdPアカウントはIdPごとに1つまで（詳細仕様） |
| sso_authorizations | state_hash | TEXT | PRIMARY KEY | 平文 `state` の SHA-256（16進文字列）。平文は保存しない |
| sso_authorizations | provider | TEXT | NOT NULL | 対象のIdP。値の検証はアプリケーション層で行う |
| sso_authorizations | code_verifier | TEXT | NOT NULL | PKCE `S256` の `code_verifier`（43〜128文字） |
| sso_authorizations | nonce | TEXT | NOT NULL | IDトークン `nonce` 照合用 |
| sso_authorizations | expires_at | TIMESTAMPTZ | NOT NULL | `created_at + 10分`。callbackで照合に成功した行は削除する。期限切れの行は削除せずに残す |
| sso_authorizations | created_at | TIMESTAMPTZ | NOT NULL, DEFAULT `NOW()` | |
| sso_authorizations | （チェック制約） | - | CHECK (`expires_at > created_at`) | |
| sso_authorizations | （インデックス） | - | `idx_sso_authorizations_expires_at` on (`expires_at`) | 期限切れレコードの掃除バッチに使う |
| sso_link_requests | token_hash | TEXT | PRIMARY KEY | 平文トークンの SHA-256（16進文字列）。平文は保存しない |
| sso_link_requests | user_id | UUID | NOT NULL, REFERENCES `users(id)` ON DELETE CASCADE | 対象アカウント。ユーザー削除で連携待ちも削除 |
| sso_link_requests | provider | TEXT | NOT NULL | 連携予定のIdP。値の検証はアプリケーション層で行う |
| sso_link_requests | subject | TEXT | NOT NULL | 連携予定のIdPアカウントID |
| sso_link_requests | email | TEXT | NOT NULL | 連携画面で表示するメールアドレス（callback時の `User.Email` のスナップショット） |
| sso_link_requests | expires_at | TIMESTAMPTZ | NOT NULL | `created_at + 10分` |
| sso_link_requests | created_at | TIMESTAMPTZ | NOT NULL, DEFAULT `NOW()` | |
| sso_link_requests | （チェック制約） | - | CHECK (`expires_at > created_at`) | |
| sso_link_requests | （インデックス） | - | `idx_sso_link_requests_user_id` UNIQUE on (`user_id`) | 1アカウントにつき1件（詳細仕様）。新規作成時は `ON CONFLICT (user_id) DO UPDATE` で既存の行を置き換える |
| sso_link_requests | （インデックス） | - | `idx_sso_link_requests_expires_at` on (`expires_at`) | 期限切れレコードの掃除バッチに使う |

- `password_hash` を NULL 許容にするマイグレーションでは、既存のCHECK制約・関連する外部キーは変更しない。パスワードを持たないアカウントは、DBでは必ず NULL で表す（空文字は CHECK 制約で拒否する）。Repository は、書き込み時（`Create`・`Update`）にドメインの空のハッシュを NULL に変換して保存し、読み込み時（`Restore`）に NULL を空のハッシュに変換してドメインに渡す。SQL での判定は `password_hash IS NULL`、ドメインでの判定は `HasPassword()` で行う
- `user_identities`・`sso_authorizations`・`sso_link_requests` の `provider` 列には、DBの CHECK 制約を付けない（[ADR-019](../adr/ADR-019-enum-management.md) の「DBにはENUM制約を持たせず、アプリ側で管理する」に従う。IdPを追加するときにマイグレーションを不要にするため）。書き込む値は `IdentityProviderRegistry` に登録された `provider` だけで、APIはパスの `{provider}` が登録されていなければ 400 を返す
- `sso_authorizations` には、[SPEC-014](./SPEC-014-account-management.md#db設計) で用途 `purpose`（`login` / `reauth`）とユーザーID `user_id` を追加する。本仕様の認可リクエストは `purpose = 'login'` で、`user_id` を持たない
- 期限切れの `sso_authorizations`・`sso_link_requests` の削除バッチは本仕様ではスコープ外とし、別Issueで扱う（レコード数は10分で自然に無効化されるため、当面は蓄積量が運用上問題になる規模にならない）

### API設計

エラーレスポンスの共通構造（`code` / `message` / `details`）は [ADR-013](../adr/ADR-013-api-error-structure.md) を参照。本仕様では、詳細仕様のエッジケースで表示を出し分けるため、`code` と `details[].code` の組み合わせで次の失敗を区別する。

| 用途 | HTTPステータス | `code` | `details[].code` | 画面の表示 |
|---|---|---|---|---|
| 認可リクエストの期限切れ・不一致・使用済み | 400 | `VALIDATION_ERROR` | `SSO_STATE_INVALID` | 「SSOでのログインの有効期限が切れました。もう一度お試しください。」 |
| IdPでメールアドレス未確認 | 400 | `VALIDATION_ERROR` | `SSO_EMAIL_UNVERIFIED` | 「IdPでメールアドレスが確認されていないため、SSOでログインできません。」 |
| 同じメールアドレスのアカウントが別方法で登録済み（同じIdPの別のIdPアカウントが連携済み・パスワードを持たない）、または大文字・小文字を区別せずに比較して一致するアカウントが2件以上ある | 409 | `CONFLICT` | `SSO_EMAIL_ANOTHER_METHOD` | 「このメールアドレスのアカウントには、別の方法でログインしてください。」 |
| IdPとの通信失敗・IDトークン検証失敗・IDトークンのメールアドレス形式不正・サインアップ競合（詳細仕様のエッジケース「未登録のメールアドレスでのSSO登録が同時に2件」） | 502 | `IDP_ERROR` | `-` | 「SSOでのログインに失敗しました。もう一度お試しください。」 |

- 502 `BAD_GATEWAY` + `code: IDP_ERROR` は本仕様固有のコード。IdP（および同等扱いの外部要因・一時的な競合）が起点のエラーをまとめて返す
- 500 `INTERNAL_ERROR` と `message` 固定は従来通り（[ADR-013](../adr/ADR-013-api-error-structure.md)）。SPAは `code`・`details[].code` で分岐し、知らないコードは「SSOでのログインに失敗しました。もう一度お試しください。」で表示する

| メソッド | パス | 認証 | リクエスト | レスポンス | エラー（HTTPステータス） |
|---|---|---|---|---|---|
| POST | /auth/sso/{provider}/authorizations | 不要 | なし（path のみ） | 200 `{ authorizationUrl }` + Set-Cookie `sso_state` | 400 `VALIDATION_ERROR` / 429 `TOO_MANY_REQUESTS` / 502 `IDP_ERROR` / 500 `INTERNAL_ERROR` |
| POST | /auth/sso/{provider}/callback | 不要 | `code`, `state`（Cookie `sso_state`） | 200 `{ status, email? }` + Set-Cookie `session_id` または `sso_link` | 400 `VALIDATION_ERROR` / 409 `CONFLICT` / 502 `IDP_ERROR` / 500 `INTERNAL_ERROR` |
| GET | /auth/sso/links/current | Cookie `sso_link` | なし | 200 `{ email }` | 410 `GONE` + `sso_link` 失効 / 500 `INTERNAL_ERROR` |
| POST | /auth/sso/links/current | Cookie `sso_link` | `password` | 200 `UserResponse` + Set-Cookie `session_id`・`sso_link` 失効 | 400 `VALIDATION_ERROR` / 401 `UNAUTHORIZED` / 410 `GONE` + `sso_link` 失効 / 409 `CONFLICT` / 500 `INTERNAL_ERROR` |
| DELETE | /auth/sso/links/current | Cookie `sso_link` | なし | 204 + `sso_link` 失効 | 500 `INTERNAL_ERROR` + `sso_link` 失効 |

`POST /auth/login` は既存エンドポイント（[SPEC-001](./SPEC-001-auth.md)・[SPEC-011](./SPEC-011-account-lock-password-reset.md)）。本仕様で 401 `UNAUTHORIZED` の発生条件に「対象アカウントが `password_hash IS NULL`（SSOで作成したアカウント）」を追加する（レスポンスボディは従来と同一）。

#### POST /auth/sso/{provider}/authorizations

ログイン・サインアップ画面の「SSOでログイン」ボタンから送る。IdPごとに `provider` を切り替えても呼び出し元ユースケースは変わらない。本人確認用の認可リクエスト（`purpose = "reauth"`）の作成は [SPEC-014](./SPEC-014-account-management.md#post-authssoproviderauthorizations) を参照。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| path | provider | string | 必須 | `mock` のみ受け付ける（本仕様の範囲） | IdPの識別子 |

ボディなし。

##### レスポンス（200 OK）

| フィールド | 型 | null許容 | 説明 |
|---|---|---|---|
| authorizationUrl | string | 否 | IdPの認可エンドポイントURL。SPAはこのURLに `location.assign` でページ遷移する |
| Set-Cookie: sso_state | header | 否 | `<平文state>; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=600`（10分）。`SameSite=Lax` にする理由: IdPからの `GET /sso/callback` へのトップレベル遷移でSPAが Cookie を読まないが、SPAから `POST /auth/sso/{provider}/callback` を呼ぶときは同サイト扱いで Cookie が送信されるため、Lax で十分。`Strict` でも機能するが将来の遷移経路の変更に耐えるため Lax を選ぶ |

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 400 | VALIDATION_ERROR | - | `provider` が許可リストにない |
| 429 | TOO_MANY_REQUESTS | - | 同一IPアドレスからの認可リクエストの作成が、直近10分間で30回に達している。`Retry-After` ヘッダに、次に作成できるまでの秒数を付ける。回数は、認可リクエストを保存した（200 を返した）ものだけを数える |
| 502 | IDP_ERROR | - | IdPのディスカバリに失敗した、または2秒以内に終わらなかった（そのIdPを初めて使うとき・前回失敗したとき）。認可リクエストは保存しない |
| 500 | INTERNAL_ERROR | - | DB障害・`crypto/rand` の読み取り失敗・レスポンスのマーシャリング失敗など内部エラー |

#### POST /auth/sso/{provider}/callback

`/sso/callback` 画面から送る。IDトークンを検証し、連携済み・新規登録・連携画面の3分岐のどれかを返す。結果の分岐は HTTP ステータスではなく `status` フィールドで区別する（成功系の3分岐は同じ 200）。照会した認可リクエストが `purpose = 'reauth'` の場合は、この3分岐を行わず、[SPEC-014](./SPEC-014-account-management.md#post-authssoprovidercallback) の本人確認の分岐で処理する（`status = reauthenticated`。`session_id`・`sso_link` は発行しない）。`logged_in`・`registered` で発行するセッションには、発行方法 `sso` を記録する（[SPEC-016](./SPEC-016-two-factor-authentication.md#post-authssoprovidercallback)）。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| path | provider | string | 必須 | `mock` のみ受け付ける | IdPの識別子 |
| body | code | string | 必須 | 空文字不可 | IdPから渡された認可コード |
| body | state | string | 必須 | 空文字不可 | IdPから渡された `state`。Cookie `sso_state` と照合する |
| cookie | sso_state | string | 必須 | - | 認可リクエスト作成時にSPAに渡した平文 `state`。SHA-256ハッシュで `sso_authorizations.state_hash` と照合する |

##### レスポンス（200 OK）

ボディは `status` に応じて次の形。

| フィールド | 型 | null許容 | 説明 |
|---|---|---|---|
| status | string | 否 | `logged_in` / `registered` / `link_required` のいずれか |
| email | string（email） | 否（空のときはフィールドごと省略する） | `status = link_required` のときだけ返す。連携画面に表示するメールアドレス |

`Set-Cookie` は `status` に応じて次を付ける。

| status | Set-Cookie |
|---|---|
| logged_in | `session_id=<平文トークン>; Path=/; HttpOnly; Secure; SameSite=Strict; Max-Age=2592000`（SPEC-001 と同じ） |
| registered | `session_id=<平文トークン>; Path=/; HttpOnly; Secure; SameSite=Strict; Max-Age=2592000` |
| link_required | `sso_link=<平文トークン>; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=600`（10分） |

body の `state` が Cookie `sso_state` と一致した送信への応答では、`status` にかかわらず、またエラー応答（`SSO_STATE_INVALID`・409・502・500）でも、`Set-Cookie: sso_state=; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=0` を付けて `sso_state` を失効させる（その state の認可リクエストは、使い終わったか、使えなくなっているため）。Cookie `sso_state` がない・body の `state` と一致しない送信と、`details` が空の 400 には `Set-Cookie` を付けない（別のタブで進行中のSSOや、第三者に踏ませたリンクによって、進行中のSSOの `sso_state` を消さないため）

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 400 | VALIDATION_ERROR | - | `provider` が許可リストにない、ボディの JSON デコードに失敗した、または `code`・`state` が空 |
| 400 | VALIDATION_ERROR | SSO_STATE_INVALID | Cookie `sso_state` がない、body `state` と Cookie `sso_state` が不一致、`sha256(state)` が `sso_authorizations.state_hash` にない、`expires_at <= NOW()`、認可リクエストの `provider` がパスの `{provider}` と一致しない（別のIdP向けに作った認可リクエスト）、または処理中に別のリクエストが先に `state_hash` を削除した（使用済み） |
| 400 | VALIDATION_ERROR | SSO_EMAIL_UNVERIFIED | IDトークンのIdPアカウントが未連携で、`email_verified` クレームが `true` でない（クレームがない場合を含む）。連携済みのIdPアカウントでは返さない |
| 409 | CONFLICT | SSO_EMAIL_ANOTHER_METHOD | IDトークンのIdPアカウントが未連携で、同じメールアドレスのアカウントに (A) 同じIdPの別のIdPアカウントが連携済み、または (B) パスワードを持たない（別のIdPで作成した）、のいずれか。または、大文字・小文字を区別せずに比較してIDトークンのメールアドレスに一致するアカウントが2件以上ある。別のIdPだけが連携済みでパスワードを持つアカウントは `link_required` にする（IdPごとに1つまで連携できるため） |
| 502 | IDP_ERROR | - | IdPのトークンエンドポイントがエラーを返した、IdPとのやり取り（ディスカバリ・JWKS・トークン）が2秒以内に終わらない・接続に失敗した、IDトークンの署名・`iss`・`aud`・`exp`・`nonce` 検証に失敗、IDトークンのIdPアカウントが未連携で、`email` クレームがドメイン形式（`user.NewEmail`）に通らない、またはSSOでの登録時に users の UNIQUE (`email`) 違反・user_identities の UNIQUE (`provider`, `subject`) 違反で失敗した（詳細仕様のエッジケース） |
| 500 | INTERNAL_ERROR | - | DB障害・セッショントークン生成失敗・レスポンスのマーシャリング失敗など内部エラー |

- `sso_authorizations` の照合・削除は、`state_hash` で `SELECT ... FOR UPDATE` → 行があれば DELETE → COMMIT の順に行い、同じ `state` の同時使用を直列化する（one-shot）。失効・無効の場合はトランザクションをロールバックして `SSO_STATE_INVALID` を返す
- IdPアカウントが未連携の場合は、トランザクションの最初に `pg_advisory_xact_lock(hashtext(lower(email)))` を取り、その中で連携済みかどうかと、`lower(email)` での登録済み判定をやり直してから分岐する。既存の users 行がない状態の同時の登録は `FOR UPDATE` で直列化できないため、メールアドレス（小文字化した値）を単位にした advisory lock で直列化する（既存の行の直列化は SPEC-011 と同じく `FOR UPDATE` で行う）。ロックはトランザクションの終了で解放される。ロック待ちの間に別の処理が登録・連携を済ませていた場合は、やり直した判定の結果（`logged_in`・`link_required`・409）を返す
- `status = registered` のときは、UUID v4のユーザーID生成・users への `INSERT`（`password_hash = NULL`）・user_identities への `INSERT`・sessions への `INSERT` を、上記の advisory lock を取ったのと同じトランザクション（[ADR-024](../adr/ADR-024-transaction-management.md)）で行う。users の UNIQUE (`email`) 違反（パスワードでのサインアップと同時に同じメールアドレスで登録された）と user_identities の UNIQUE (`provider`, `subject`) 違反は、どちらもロールバックして 502 `IDP_ERROR` を返す
- `status = link_required` のときは、`sso_link_requests` に `INSERT ... ON CONFLICT (user_id) DO UPDATE` で新しい行を書き、同じ `user_id` の既存の行を置き換える（詳細仕様「古い連携待ちの状態を削除し、新しい連携待ちの状態で連携画面を表示する」）。DELETE してから INSERT する順にはしない。INSERT の外部キー確認が users 行をロックするため、users 行 → 連携待ちの順にロックする `POST /auth/sso/links/current` とロックの順序が逆になり、デッドロックする。upsert で既存の行を置き換える場合は `user_id` が変わらないため外部キーを確認せず、users 行をロックしない
- `ExchangeCode` の呼び出しは2秒で打ち切り、期限を過ぎたら 502 `IDP_ERROR` を返す。IdPへのHTTP通信1回ごとの2秒の上限は、`ExchangeCode` の期限とは別に設ける（送信の処理とは別に行われるJWKSの取得には `ExchangeCode` の期限が効かないため。実現方法は [ADR-043](../adr/ADR-043-oidc-identity-provider-abstraction.md) の決定10）。JWKSはIdPごとにキャッシュし、IDトークンの `kid` がキャッシュにない場合だけ取得し直す（詳細仕様「非機能要件の3秒以内を満たすため」）

#### GET /auth/sso/links/current

連携画面（`/sso/link`）が、画面の再読み込み・初回表示時に Cookie `sso_link` が有効かを確認し、表示するメールアドレスを取得するために呼ぶ。レスポンスの `twoFactorEnabled` は [SPEC-016](./SPEC-016-two-factor-authentication.md#get-authssolinkscurrent) で追加する。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| cookie | sso_link | string | 必須 | - | 連携待ちの状態を特定する平文トークン。SHA-256ハッシュで `sso_link_requests.token_hash` と照合する |

##### レスポンス（200 OK）

| フィールド | 型 | null許容 | 説明 |
|---|---|---|---|
| email | string（email） | 否 | 連携画面に表示するメールアドレス |

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 410 | GONE | - | Cookie `sso_link` がない、`sha256(token)` に一致する行がない、`expires_at <= NOW()`、または対象ユーザーが削除済み（JOIN で users 行が取れない）。SPAはこの応答で「連携の有効期限が切れました」を表示する。`Set-Cookie: sso_link=; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=0` を付けて Cookie を失効させる（使えない Cookie を再読み込みのたびに送らせないため） |
| 500 | INTERNAL_ERROR | - | DB障害・レスポンスのマーシャリング失敗など内部エラー |

#### POST /auth/sso/links/current

連携画面の「連携してログイン」ボタンから送る。パスワードを検証し、成功すれば連携・セッション発行・失敗回数リセットを同一トランザクションで行う。失敗ならSPEC-011 の失敗回数加算・ロック・ロック通知メールの流れに乗せる。成功時に発行するセッションには発行方法 `sso` を記録する。この記録と、連携先のアカウントの2要素認証が有効な場合の `code`・エラー・処理の追加は [SPEC-016](./SPEC-016-two-factor-authentication.md#post-authssolinkscurrent) を参照する。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| cookie | sso_link | string | 必須 | - | 連携待ちの状態を特定する平文トークン |
| body | password | string | 必須 | 空文字不可（画面は空のまま送信しない）。形式（長さ・文字種）が不正な値は 400 にせず、ダミーハッシュと照合してから不一致（401）として扱う（SPEC-011 のログインと同じ） | 既存アカウントのパスワード |

##### レスポンス（200 OK）

| フィールド | 型 | null許容 | 説明 |
|---|---|---|---|
| id | string（UUID v4） | 否 | ユーザーID |
| email | string（email） | 否 | メールアドレス |
| displayName | string | 否 | 表示名 |
| Set-Cookie: session_id | header | 否 | `<平文トークン>; Path=/; HttpOnly; Secure; SameSite=Strict; Max-Age=2592000`（SPEC-001 と同じ） |
| Set-Cookie: sso_link | header | 否 | `sso_link=; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=0`（連携完了で失効） |

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 400 | VALIDATION_ERROR | - | リクエストボディの JSON デコードに失敗した、または `password` が空 |
| 401 | UNAUTHORIZED | - | `password` が不一致、アカウントがロック中、または照合に使った `password_hash` が users 行をロックして読み直した値と異なる（照合中に再設定された）。SPEC-011 と同じく区別せず同一の 401 を返す。ロック中でなく、照合に使ったハッシュが現在の値と同じで不一致だった場合だけ失敗回数を加算し、5回目ならロックしてロック通知メールの送信要求を同一トランザクションで出す |
| 410 | GONE | - | Cookie `sso_link` がない、`sha256(token)` に一致する行がない、`expires_at <= NOW()`、または対象のユーザーが削除済み（連携待ちを参照した後、users 行をロックする前に削除された場合を含む）。SPAはこの応答で「連携の有効期限が切れました」を表示し「ログイン画面へ戻る」リンクを出す。GET と同じく `Set-Cookie: sso_link=; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=0` を付けて Cookie を失効させる |
| 409 | CONFLICT | SSO_EMAIL_ANOTHER_METHOD | 連携時に `user_identities` への INSERT が UNIQUE (`provider`, `subject`) で失敗した（callback と連携確定の間に、同じIdPアカウントが別のアカウントに連携された）。SPAは「このメールアドレスのアカウントには、別の方法でログインしてください。」を表示する |
| 500 | INTERNAL_ERROR | - | DB障害・bcrypt 比較失敗・セッショントークン生成失敗・レスポンスのマーシャリング失敗など内部エラー |

##### 処理順序（要点）

SPEC-011 の `LoginCommand` と同じく、bcrypt の照合は行ロックを持つ前に1回だけ行い、行ロック後は読み直した値で判定する。

1. Cookie `sso_link` と `password` の存在検証（400）
2. `sha256(token)` で `sso_link_requests` を参照する（期限切れ・未存在なら 410）
3. 連携待ちの `user_id` でユーザーを取得する（ユーザーがいなければ 410）
4. 取得した `password_hash` と bcrypt で1回照合する。`password` の形式が不正な場合は、ダミーハッシュと照合してから不一致として扱う（タイミング対策、[SPEC-011](./SPEC-011-account-lock-password-reset.md)）
5. BEGIN → `users` 行を `SELECT ... FOR UPDATE` → `sso_link_requests` を `SELECT ... FOR UPDATE`（users 行を先にロック、SPEC-011 と同じデッドロック回避順）。users 行・連携待ちのどちらかがなくなっていれば ROLLBACK して 410
6. ロック中、または読み直した `password_hash` が4で照合に使った値と異なる場合は、失敗回数・ロックを変えずに COMMIT して 401
7. 4で一致していれば user_identities INSERT・failed_login_count=0・locked_until=NULL・sso_link_requests DELETE・sessions INSERT（`issued_via = 'sso'`。[SPEC-016](./SPEC-016-two-factor-authentication.md#post-authssolinkscurrent)）→ COMMIT
8. 4で不一致なら SPEC-011 の `RecordLoginFailure` を呼び、ロック時は `account_locked` の送信要求を同一トランザクションで INSERT → COMMIT して 401。`sso_link_requests` は削除しない（詳細仕様「連携待ちの状態は有効期限まで残す」）

#### DELETE /auth/sso/links/current

連携画面の「キャンセル」リンクから送る。連携待ちの状態を削除する。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| cookie | sso_link | string | 任意 | - | 連携待ちの状態を特定する平文トークン。欠落・不正でも 204 を返す（キャンセルの冪等性のため） |

##### レスポンス（204 No Content）

ボディなし。`Set-Cookie: sso_link=; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=0` を付けて Cookie を失効させる。Cookie が無効・期限切れでも同じレスポンスを返す。

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 500 | INTERNAL_ERROR | - | DB障害・レスポンスのマーシャリング失敗など内部エラー。この場合も 204 と同じ `Set-Cookie` で Cookie を失効させる（ユーザーはキャンセルを選んでおり、削除に失敗しても連携画面に戻らせないため） |

#### POST /auth/login（変更点）

[SPEC-001](./SPEC-001-auth.md#post-authlogin) と [SPEC-011](./SPEC-011-account-lock-password-reset.md#post-authlogin変更点) を参照。本仕様では以下だけを追加する。

- 401 `UNAUTHORIZED` の発生条件に「対象アカウントが `password_hash IS NULL`（SSOで作成したアカウント）」を追加する
- パスワードを持たないアカウントに対する照合は、未登録と同じくダミーハッシュで bcrypt 比較を1回行う（タイミング対策、[#240](https://github.com/Haya372/ai-trial/issues/240) と同じ方針）
- パスワードを持たないアカウントの失敗は `failed_login_count` に加算しない（詳細仕様「パスワードを持たないアカウントへのメールアドレス + パスワードでのログイン失敗は、失敗回数に加算しない」）
- レスポンスの 401 `message` は従来と同一（アカウント種別をレスポンスから区別させない）。SPAはログイン失敗時に「メールアドレスまたはパスワードが正しくありません。SSOで登録した場合は「SSOでログイン」をお使いください。」を表示する

#### 計測

[ADR-014](../adr/ADR-014-observability-policy.md) のRED方式に沿って以下を追加する。

| メトリクス | 種類 | ラベル | 説明 |
|---|---|---|---|
| `sso_callbacks_total` | Counter | `provider`, `result` | `POST /auth/sso/{provider}/callback` の結果ごとの件数。照会した認可リクエストが `purpose = 'reauth'` の応答は数えない（[SPEC-014](./SPEC-014-account-management.md) の `reauthentications_total` に数える）。`result` ∈ `logged_in` / `registered` / `link_required` / `error_validation`（`details` が空の 400。`provider` が許可リストにない、ボディを解釈できない、`code`・`state` が空）/ `error_state_invalid` / `error_email_unverified` / `error_email_conflict` / `error_idp` / `error_internal`。返したすべての応答（照会した認可リクエストが `purpose = 'reauth'` のものを除く）をいずれか1つに数える |
| `sso_callback_duration_seconds` | Histogram | `provider` | `POST /auth/sso/{provider}/callback` の処理時間（非機能要件の3秒以内の確認用）。`purpose = 'reauth'` の応答は含めない |
| `sso_link_completions_total` | Counter | `provider`, `result` | `POST /auth/sso/links/current` の結果ごとの件数。`result` ∈ `linked` / `password_mismatch`（ロック中でない不一致、照合中にパスワードが再設定された場合を含む）/ `locked` / `expired`（410）/ `conflict`（409）/ `two_factor_required`（400 `TWO_FACTOR_REQUIRED`。[SPEC-016](./SPEC-016-two-factor-authentication.md#計測-1)）/ `error_validation`（400）/ `error_internal`（500）。返したすべての応答をいずれか1つに数える |

`provider` ラベルには、`IdentityProviderRegistry` に登録された値か `unknown` のどちらかだけを入れる（任意の文字列でリクエストを送るたびに時系列が増え、ラベルの種類が際限なく増えるのを防ぐため）。

- `sso_callbacks_total`・`sso_callback_duration_seconds`: パスの `{provider}` が登録されていればその値、登録されていなければ `unknown` を入れる
- `sso_link_completions_total`: 連携待ち（`sso_link_requests`）を取得できた応答では、その連携待ちの `provider` を入れる。連携待ちを取得する前に返す応答（Cookie `sso_link` がない・値が空、ボディを解釈できない、パスワードが空）と、取得できなかった応答（連携待ちがない、検索で内部エラーが起きた）では `unknown` を入れる

成功指標（PRDの99%以上）は `sso_callbacks_total{result=~"logged_in|registered|link_required"} / sso_callbacks_total` で算出する。IdPでキャンセル・エラーになった戻りはサーバーに送らないため、`sso_callbacks_total` の全件が「IdPでの認証に成功して戻ったリクエスト」に当たる。

#### API呼び出しシーケンス

##### SSOでのログイン開始

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant UI as ログイン/サインアップ画面
    participant API as /auth/sso/{provider}/authorizations
    participant UC as CreateAuthorizationCommand
    participant IdPPort as IdentityProvider
    participant DB
    participant IdP

    User->>UI: 「SSOでログイン」をクリック
    UI->>UI: ボタンを無効化し「IdPへ移動しています…」を表示
    UI->>UI: sessionStorage から本人確認の用途と操作の種類を削除（SPEC-014）
    UI->>API: POST /auth/sso/mock/authorizations
    API->>UC: Execute(provider)
    UC->>UC: IdentityProviderRegistry.Get(provider)
    UC->>UC: state = base64url(crypto/rand.Read(32))<br/>nonce = base64url(crypto/rand.Read(32))<br/>code_verifier を生成（PKCE。生成方法は ADR-043）
    UC->>IdPPort: BuildAuthorizationURL(ctx, state, nonce, code_verifier)（初回はディスカバリを含む）
    alt ディスカバリの失敗・2秒以内に終わらない
        IdPPort-->>UC: エラー
        API-->>UI: 502 IDP_ERROR（認可リクエストは保存しない）
        UI->>User: ボタンを有効に戻し「SSOでのログインを開始できませんでした…」を表示
    else 成功
        IdPPort-->>UC: authorizationUrl
        UC->>DB: INSERT sso_authorizations (state_hash=sha256(state),<br/>provider, code_verifier, nonce, expires_at=NOW+10min)
        UC-->>API: {authorizationUrl, state}
        API-->>UI: 200 {authorizationUrl} + Set-Cookie: sso_state=<state>
        UI->>IdP: location.assign(authorizationUrl)
    end
```

##### IdPからの戻り（3分岐）

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant IdP
    participant UI as /sso/callback 画面
    participant API as /auth/sso/{provider}/callback
    participant UC as CompleteAuthorizationCommand
    participant IdPPort as IdentityProvider
    participant DB

    IdP->>UI: GET /sso/callback?code=…&state=…
    UI->>UI: URL から {code, state} を読み取り、<br/>history.replaceState でクエリを削除
    alt error が付いている
        Note over UI: サーバーに送らずログイン画面へ（access_denied は無言、他はエラー表示）
    else error が付いていない
        UI->>API: POST /auth/sso/mock/callback {code, state} (Cookie: sso_state)
        API->>UC: Execute(provider, code, state, cookieState)
        UC->>UC: cookieState と state の一致確認、sha256(state) を算出
        UC->>DB: BEGIN
        UC->>DB: SELECT provider, code_verifier, nonce, expires_at, purpose, user_id, created_at FROM sso_authorizations<br/>WHERE state_hash=? FOR UPDATE（期限切れはアプリで expires_at <= NOW として判定する）
        alt cookie不一致・Cookieなし
            UC->>DB: ROLLBACK
            API-->>UI: 400 VALIDATION_ERROR / SSO_STATE_INVALID（Set-Cookie なし）
            UI->>User: 「SSOでのログインの有効期限が切れました…」
        else 存在しない・期限切れ・provider がパスの {provider} と不一致
            UC->>DB: ROLLBACK
            API-->>UI: 400 VALIDATION_ERROR / SSO_STATE_INVALID + sso_state 失効
            UI->>User: 「SSOでのログインの有効期限が切れました…」
        else 存在し、purpose = 'reauth'
            Note over UC,DB: 以降はこの3分岐を行わず、SPEC-014 の本人確認の分岐で処理する（status = reauthenticated）
        else 存在し、purpose = 'login'
            UC->>DB: DELETE FROM sso_authorizations WHERE state_hash=?
            UC->>DB: COMMIT
            UC->>UC: IdentityProviderRegistry.Get(provider)
            UC->>IdPPort: ExchangeCode(code, code_verifier, nonce)
            IdPPort-->>UC: IdPClaims{subject, email, email_verified, name} または エラー
            alt IdP側エラー・IDトークンの検証失敗
                API-->>UI: 502 IDP_ERROR
                UI->>User: 「SSOでのログインに失敗しました…」
            else IDトークンを取得できた
                UC->>DB: SELECT user_id FROM user_identities<br/>WHERE provider=? AND subject=?
                alt 連携済み（status=logged_in）
                    UC->>DB: BEGIN
                    UC->>DB: SELECT ... FROM users WHERE id=user_id（ロック中でもセッションを発行）
                    UC->>DB: INSERT sessions（issued_via='sso'。SPEC-016）
                    UC->>DB: COMMIT
                    API-->>UI: 200 {status:"logged_in"} + Set-Cookie: session_id
                    UI->>User: カレンダー画面へ遷移
                else 未連携で email_verified が true でない（email の形式より先に判定する）
                    API-->>UI: 400 VALIDATION_ERROR / SSO_EMAIL_UNVERIFIED
                    UI->>User: 「IdPでメールアドレスが確認されていません…」
                else 未連携で email が形式チェック（user.NewEmail）に通らない
                    API-->>UI: 502 IDP_ERROR
                    UI->>User: 「SSOでのログインに失敗しました…」
                else 未連携
                    UC->>DB: BEGIN
                    UC->>DB: SELECT pg_advisory_xact_lock(hashtext(lower(email)))<br/>（同じメールアドレスの未連携の処理を直列化する）
                    UC->>DB: SELECT user_id FROM user_identities<br/>WHERE provider=? AND subject=?（ロック後に再確認）
                    UC->>DB: SELECT id, password_hash FROM users WHERE lower(email)=lower(?)
                    alt ロック待ちの間に連携済みになっていた（status=logged_in）
                        UC->>DB: INSERT sessions（issued_via='sso'。SPEC-016）
                        UC->>DB: COMMIT
                        API-->>UI: 200 {status:"logged_in"} + Set-Cookie: session_id
                        UI->>User: カレンダー画面へ遷移
                    else 大文字・小文字を区別せずに比較して2件以上一致
                        UC->>DB: ROLLBACK
                        API-->>UI: 409 CONFLICT / SSO_EMAIL_ANOTHER_METHOD
                        UI->>User: 「このメールアドレスのアカウントには、別の方法でログインしてください。」
                    else メールアドレス未登録（status=registered）
                        UC->>DB: INSERT users (password_hash=NULL, display_name=サニタイズ後)
                        UC->>DB: INSERT user_identities (user_id, provider, subject)
                        alt users または user_identities の UNIQUE 違反
                            UC->>DB: ROLLBACK
                            API-->>UI: 502 IDP_ERROR
                            UI->>User: 「SSOでのログインに失敗しました…」
                        else 成功
                            UC->>DB: INSERT sessions（issued_via='sso'。SPEC-016）
                            UC->>DB: COMMIT
                            API-->>UI: 200 {status:"registered"} + Set-Cookie: session_id
                            UI->>User: カレンダー画面へ遷移
                        end
                    else 登録済みでパスワードあり・このIdPのIdPアカウントが未連携（status=link_required）
                        UC->>UC: linkToken = base64url(crypto/rand.Read(32))
                        UC->>DB: INSERT sso_link_requests<br/>(token_hash=sha256(linkToken), user_id, provider, subject, email, expires_at=NOW+10min)<br/>ON CONFLICT (user_id) DO UPDATE（既存の連携待ちを置き換える）
                        UC->>DB: COMMIT
                        API-->>UI: 200 {status:"link_required", email} + Set-Cookie: sso_link=<linkToken>
                        UI->>User: 連携画面（/sso/link）へ遷移
                    else 登録済みで、このIdPの別のIdPアカウントが連携済み、またはパスワードなし
                        UC->>DB: ROLLBACK
                        API-->>UI: 409 CONFLICT / SSO_EMAIL_ANOTHER_METHOD
                        UI->>User: 「このメールアドレスのアカウントには、別の方法でログインしてください。」
                    end
                end
            end
        end
    end
```

##### 連携画面の表示（再読み込み含む）

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant UI as /sso/link 画面
    participant API as /auth/sso/links/current
    User->>UI: /sso/link を開く（または再読み込み）
    UI->>API: GET /auth/sso/links/current (Cookie: sso_link)
    alt 有効
        API-->>UI: 200 {email}
        UI->>User: 「{email} のアカウントがすでに登録されています…」を表示
    else 期限切れ・Cookieなし・ユーザー削除
        API-->>UI: 410 GONE + sso_link失効
        UI->>User: 「連携の有効期限が切れました…」と「ログイン画面へ戻る」リンクを表示
    end
```

##### 連携（パスワード入力 → 連携してログイン）

パスワード一致なら user_identities を作成してログイン。不一致ならSPEC-011 の失敗回数加算・ロック・通知メールの流れに乗せる。users 行を先にロックする（SPEC-011 と同じデッドロック回避順）。

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant UI as /sso/link 画面
    participant API as /auth/sso/links/current
    participant UC as LinkIdentityCommand
    participant Domain as emailnotification.New
    participant Repo as EmailNotificationRepository
    participant DB

    User->>UI: パスワードを入力して「連携してログイン」
    UI->>API: POST /auth/sso/links/current {password} (Cookie: sso_link)
    API->>UC: Execute(linkToken, password)
    UC->>DB: SELECT user_id, provider, subject, expires_at FROM sso_link_requests<br/>WHERE token_hash=sha256(linkToken)
    alt 存在しない・期限切れ
        API-->>UI: 410 GONE + sso_link失効
        UI->>User: 「連携の有効期限が切れました…」
    else 有効
        UC->>DB: FindByID(user_id)
        DB-->>UC: User(password_hash, …) または NotFound（NotFound なら 410 GONE）
        UC->>UC: bcrypt 照合を1回（読んだ password_hash と照合。形式不正はダミーハッシュと照合してから不一致扱い）
        UC->>DB: BEGIN
        UC->>DB: SELECT password_hash, failed_login_count, locked_until FROM users<br/>WHERE id=user_id FOR UPDATE
        UC->>DB: SELECT ... FROM sso_link_requests WHERE token_hash=? FOR UPDATE
        alt users 行がない・sso_link_requests 行がなくなった
            UC->>DB: ROLLBACK
            API-->>UI: 410 GONE + sso_link失効
            UI->>User: 「連携の有効期限が切れました…」
        else ロック中、または password_hash が照合に使った値と異なる
            Note over UC,DB: 失敗回数・ロック・通知メールのいずれも変更しない
            UC->>DB: COMMIT
            API-->>UI: 401 UNAUTHORIZED
            UI->>User: 「パスワードが正しくありません」を表示
        else BEGIN 前の bcrypt 照合で一致
            UC->>DB: INSERT user_identities (user_id, provider, subject)
            alt UNIQUE違反（別アカウントに同じIdPアカウントが連携された）
                UC->>DB: ROLLBACK
                API-->>UI: 409 CONFLICT / SSO_EMAIL_ANOTHER_METHOD
            else 成功
                UC->>DB: UPDATE users SET failed_login_count=0, locked_until=NULL WHERE id=user_id
                UC->>DB: DELETE FROM sso_link_requests WHERE user_id=user_id
                UC->>DB: INSERT sessions（issued_via='sso'。SPEC-016）
                UC->>DB: COMMIT
                API-->>UI: 200 {id, email, displayName} + Set-Cookie: session_id + sso_link失効
                UI->>User: カレンダー画面へ遷移
            end
        else BEGIN 前の bcrypt 照合で不一致
            Note over UC,DB: SPEC-011 と同じ: 失敗回数を1加算し、<br/>加算後5ならロックして account_locked メール送信要求
            UC->>DB: UPDATE users SET failed_login_count=…, locked_until=… WHERE id=?
            alt このリクエストでロックした
                UC->>Domain: New(id, FindByID の User, account_locked, {resetRequestUrl}, …)
                Domain-->>UC: EmailNotification(pending)
                UC->>Repo: Create(EmailNotification)
                Repo->>DB: INSERT email_notifications
            end
            UC->>DB: COMMIT
            API-->>UI: 401 UNAUTHORIZED
            UI->>User: 「パスワードが正しくありません」を表示、入力は消す、sso_link は失効させない
        end
    end
```

##### 連携のキャンセル

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant UI as /sso/link 画面
    participant API as /auth/sso/links/current
    participant UC as CancelLinkCommand
    participant DB
    User->>UI: 「キャンセル」をクリック
    UI->>API: DELETE /auth/sso/links/current (Cookie: sso_link)
    API->>UC: Execute(linkToken)
    UC->>DB: DELETE FROM sso_link_requests WHERE token_hash=sha256(linkToken)
    API-->>UI: 204 + sso_link失効
    UI->>User: ログイン画面（/login）へ遷移
```

##### メールアドレス + パスワードでのログイン（変更点）

パスワードを持たないアカウント（`password_hash IS NULL`）に対しては、SPEC-011 の未登録と同じくダミーハッシュで1回 bcrypt 照合し、`failed_login_count` を加算せずに 401 を返す。登録済みでパスワードあり・ロックの経路はSPEC-011 のシーケンスから変えない。

```mermaid
sequenceDiagram
    actor User as ユーザー
    participant UI as ログイン画面
    participant API as /auth/login
    participant UC as LoginCommand
    participant DB

    User->>UI: email, password を入力して送信
    UI->>API: POST /auth/login {email, password}
    API->>UC: Execute(email, password)
    UC->>DB: FindByEmail(email)
    DB-->>UC: User(password_hash, …) または NotFound
    alt 未登録
        UC->>UC: ダミーハッシュで bcrypt 照合（タイミング対策）
        UC-->>API: ErrPasswordMismatch
    else 登録済みで password_hash IS NULL（SSO作成）
        UC->>UC: ダミーハッシュで bcrypt 照合（タイミング対策）
        Note over UC,DB: failed_login_count は加算しない（SPEC-012）
        UC-->>API: ErrPasswordMismatch
    else 登録済みで password_hash あり
        Note over UC,DB: SPEC-011 のシーケンスに従う<br/>（FOR UPDATE → 判定 → 加算/ロック/通知メール/成功）
    end
    alt 401
        API-->>UI: 401 UNAUTHORIZED
        UI->>User: 「メールアドレスまたはパスワードが正しくありません。SSOで登録した場合は「SSOでログイン」をお使いください。」
    else 200
        API-->>UI: 200 {id, email, displayName} + Set-Cookie: session_id
        UI->>User: カレンダー画面へ遷移
    end
```
