# 空き時間共有 仕様書

- 作成日: 2026-12-18
- 更新日: 2026-12-24（SSOでIdPのキャンセル・エラーによりログイン画面へ戻る場合も `redirect` を引き継ぐように変更。タイムゾーン名 `"Local"` を受け付けないことを追記）、2026-12-20（ログイン画面から新規登録した場合と、2要素認証の2段階目を経てログインした場合も、`redirect` のパスへ遷移するように変更）、2026-12-19（タイムゾーンの扱いを、クライアントが UTC に展開して送る方式から、リンクに IANA タイムゾーン名を保存して閲覧時にサーバーが展開する方式に変更。[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md)）
- ステータス: 承認済

## PRD参照

- PRD: PRD-015 空き時間共有（`docs/prd/PRD-015-free-busy-sharing.md`）
- Issue: #573

## 対象機能

ログイン中のユーザーが、期間・曜日・時間帯・有効期限を指定して空き時間のリンクを発行し、リンクを開いたログインユーザーに、指定範囲の中の自分の予定がある時間帯を「埋まり」、それ以外を「空き」として見せる機能。閲覧者には予定のタイトル・場所・メモ・URL・タグ・件数を返さない。発行者は発行済みのリンクを一覧で確認し、いつでも無効にできる。
振る舞いが関わる他の仕様書: [SPEC-001 ユーザー認証](./SPEC-001-auth.md)（ログイン・未ログイン時のアクセス）、[SPEC-002 カレンダー表示](./SPEC-002-calendar-view.md)（カレンダー画面のヘッダー・表示する予定）、[SPEC-004 予定共有](./SPEC-004-event-sharing.md)（共有から追加した予定・トークンの方式）、[SPEC-009 繰り返し予定](./SPEC-009-recurring-events.md)（繰り返しの各回・サマータイムの扱い）、[SPEC-012 SSOログイン](./SPEC-012-sso-login.md)（SSOでのログイン）、[SPEC-014 アカウント管理](./SPEC-014-account-management.md)（退会）。

## 詳細仕様

本仕様の「空き時間のリンク」の用語・ビジネスルールは [FreeBusyLink ドメイン](../domain/freebusylink.md) に定義する。

### 基本フロー

#### 空き時間の共有画面の表示

1. カレンダー画面のヘッダーの「アカウント設定」リンクの左に「空き時間の共有」リンクを表示する。クリックすると空き時間の共有画面（`/free-busy-links`）へ遷移する
2. 空き時間の共有画面はログイン中だけ表示できる（未ログインならSPEC-001の「未ログイン時のアクセス」と同じくログイン画面へ遷移する）。画面の左上に「カレンダーへ戻る」リンク（`/` へ遷移）、見出し「空き時間の共有」、「リンクを発行」ボタン、発行済みのリンクの一覧を上から順に表示する
3. 表示時（再読み込みを含む）に発行済みのリンクの一覧をサーバーから取得する。一覧には、有効期限を過ぎていないリンクだけを、発行日時の新しい順に表示する。各行に以下と「無効にする」ボタンを表示する
   - 宛先メモ（未入力なら「宛先メモなし」）
   - 期間「{YYYY年M月D日}〜{YYYY年M月D日}」
   - 曜日（「月・火・水・木・金」のように月曜始まりで並べる）と時間帯「{H:mm}〜{H:mm}」。時間帯の終了が24:00（`endMinute = 1440`）のときは「24:00」と表示する
   - 有効期限「{YYYY年M月D日 H:mm}まで」
   - 発行日時「{YYYY年M月D日 H:mm}に発行」
4. 日付・時刻は、リンクに保存したタイムゾーン（発行時の端末のタイムゾーン）で表示する。リンクのタイムゾーンが閲覧中の端末のタイムゾーンと異なる行には「（{タイムゾーン名}）」を時間帯の後ろに添える
   - 期間・曜日・時間帯は保存したローカルの値をそのまま表示し、有効期限・発行日時（UTC）はリンクのタイムゾーンで書式化する
   - ブラウザがその行のタイムゾーン名を `Intl.DateTimeFormat` で解釈できない（`RangeError` を投げる）場合は、その行の有効期限・発行日時を端末のタイムゾーンで書式化し、行の末尾に「（{タイムゾーン名}を解釈できないため、有効期限と発行日時は端末のタイムゾーンで表示しています）」を添える。ほかの行の表示と「無効にする」ボタンはそのまま使える
5. 有効なリンクが1件もない場合は、一覧の位置に「発行中の空き時間のリンクはありません。」を表示する

#### 空き時間のリンクの発行

1. 「リンクを発行」ボタンをクリックすると、見出し「空き時間のリンクを発行」のダイアログを開く。ダイアログには以下の入力欄と、「予定の中身（タイトル・場所・メモなど）は相手に表示されません。予定がある時間帯だけが『埋まり』として表示されます。」という説明、「発行」ボタン、「キャンセル」ボタンを表示する
   - 「宛先メモ」: テキスト入力。初期値は空。自分だけが一覧で見る、誰に渡したリンクかのメモ
   - 「期間」: 開始日・終了日の日付入力。初期値は、今日を含む週の翌週の月曜日〜日曜日
   - 「曜日」: 月〜日の7つのチェックボックス。初期値は月〜金にチェック
   - 「時間帯」: 開始時刻・終了時刻の選択（0:00〜24:00を30分刻み）。初期値は9:00〜18:00
   - 「有効期限」: 日時入力。初期値は期間の終了日の翌日0:00。ユーザーが「有効期限」を一度でも編集するまで、期間の終了日の変更に合わせて初期値を自動更新する。ユーザーが編集した後は、期間の終了日を変えても自動更新しない（ユーザーの入力を上書きしない）
2. 「発行」をクリックすると、入力値を制約条件で確認したうえで、入力値（宛先メモ・開始日・終了日・曜日・時間帯の開始分・終了分・有効期限（UTC）・端末のIANAタイムゾーン名）をサーバーに送って空き時間のリンクを発行する。期間・曜日・時間帯のUTC展開はサーバーがリンクのタイムゾーンで行う（[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md)）
3. 発行に成功すると、ダイアログの内容を、見出し「空き時間のリンクを発行しました」、完全なURL（`{オリジン}/free-busy/{token}`）を表示した読み取り専用の入力欄、「コピー」ボタン、「このURLは今だけ表示されます。閉じた後は確認できません。」という説明、「閉じる」ボタンに切り替える。「コピー」をクリックするとURLをクリップボードにコピーし、ボタンの表示を2秒間「コピーしました」に変える
4. 「閉じる」をクリックするとダイアログを閉じ、発行したリンクを一覧の先頭に追加する
5. 期間・曜日・時間帯の異なるリンクを、相手ごとに別々に発行できる

#### 空き時間のリンクの無効化

1. 一覧の行の「無効にする」をクリックすると、見出し「このリンクを無効にしますか？」、本文「無効にすると、このリンクを開いても空き時間が表示されなくなります。元に戻せません。」、「無効にする」ボタン（破壊的な操作の色）、「キャンセル」ボタンのダイアログを開く
2. 「無効にする」をクリックすると、そのリンクを削除する。ダイアログを閉じ、一覧から行を取り除き、トースト「リンクを無効にしました」を表示する

#### 空き時間の閲覧

1. ログイン中のユーザーが空き時間のリンク（`/free-busy/{token}`）を開くと、空き時間をサーバーから取得する
2. 画面には、見出し「{発行者の表示名}さんの空き時間」と、「時刻は{タイムゾーン名}で表示しています。」（リンクのタイムゾーン）を表示し、その下に日ごとの一覧を表示する
3. 日ごとの一覧は、期間の中で指定曜日に当たる日を日付の昇順に並べ、各日に見出し「{M月D日}（{曜日}）」と、その日の時間帯を区切った枠を開始時刻の昇順に表示する
   - 各枠は「{H:mm}〜{H:mm}」と「空き」または「埋まり」を表示する。リンクの時間帯の終了が24:00（閲覧APIが返す `endMinute = 1440`）で、その日の最後の枠の終了が時間帯の終了に当たるときは、終了を「24:00」と表示する。翌日の0:00がサマータイムでとばされる日（終了のUTCを書式化すると「1:00」などになる日）も、この規則で「24:00」と表示する。それ以外の枠は、終了のUTCをリンクのタイムゾーンで書式化して表示する
   - 時間帯の中で、発行者のカレンダーに表示される予定（自分で作成した予定・繰り返し予定の各回・共有から追加した予定）と1分でも重なる部分を「埋まり」、それ以外を「空き」とする
   - 重なる予定・隣接する予定（ある予定の終了日時と別の予定の開始日時が同じ）の時間帯は、1つの「埋まり」の枠にまとめる
   - 時間帯の外（指定していない曜日・時間帯の前後）は表示しない
4. 空き時間は、リンクを開いた時点（画面の表示時・再読み込み時）の発行者の予定から判定する。発行後に追加・変更・削除した予定も反映する
5. 閲覧時点より前の部分は表示しない。終了時刻が閲覧時点以前の枠は表示せず、閲覧時点をまたぐ枠は開始時刻を閲覧時点（分未満を切り上げ）に変えて表示する。枠が1つも残らない日は表示しない
6. 表示できる日が1日もない場合（期間がすべて過去になった場合を含む）は、日ごとの一覧の位置に「表示できる空き時間はありません。」を表示する
7. 画面には予定のタイトル・場所・メモ・URL・タグ・件数を表示せず、APIもそれらを返さない
8. 発行者本人がリンクを開いた場合も、ほかのユーザーと同じ表示にする

#### 未ログインでの閲覧

1. 未ログインのユーザーが空き時間のリンクを開くと、ログイン画面（`/login?redirect=/free-busy/{token}`）へ遷移する。閲覧画面（`/free-busy/{token}`）は、ログイン中だけ表示できる画面の共通の確認（SPEC-001 の「未ログイン時のアクセス」。`redirect` を付けずにログイン画面へ遷移する）の対象にしない。SPEC-004 の共有ページ（`/share/{token}`）と同じく共通の確認の外に置き、閲覧APIが401を返したときに、画面が `redirect` を付けてログイン画面へ遷移する
2. ログイン画面でメールアドレス・パスワードでログインに成功すると、カレンダー画面ではなく `redirect` のパスへ遷移し、空き時間を表示する。2要素認証が有効で2段階目に進む場合（[SPEC-016](./SPEC-016-two-factor-authentication.md) の `status = "two_factor_required"`）は、認証コード入力画面へ `/login/two-factor?redirect=<同じ値>` で遷移し、2段階目でログインに成功したら `redirect` のパスへ遷移する。認証コード入力画面からログイン画面へ戻る遷移（「ログイン画面へ戻る」リンク・2段階目の待ちの状態の期限切れ）も `/login?redirect=<同じ値>` にする。`redirect` が4で従わない値のときは、どちらの画面にも引き継がない
3. ログイン画面またはサインアップ画面で「SSOでログイン」を選んだ場合は、IdPへ遷移する前に、`sessionStorage` に残っている遷移先のパスを削除してから、その画面の `redirect`（下の4で従う値のときだけ）を保存する。`/sso/callback` 画面は、表示時に保存したパスを読み出して、サーバーの結果・`error` の有無にかかわらず削除する。SPEC-012 の `status = "logged_in"` でログインが完了したとき、または `status = "registered"` でアカウントを登録したときだけ、読み出したパスがあればそのパスへ遷移する。パスがなければ SPEC-012 のとおりカレンダー画面（`/`）へ遷移する。SPEC-012 でログイン画面（`/login`）へ遷移する結果（`error=access_denied`・それ以外の `error`・コールバックAPIのエラー）のときは、読み出したパスがあれば `/login?redirect=<パス>` へ遷移する（IdPでキャンセルしたあとパスワードでログインし直しても、空き時間を表示できるようにするため）。それ以外の結果は SPEC-012 のとおりに遷移する
4. `redirect` に従うのは、値の全体が `^/free-busy/[A-Za-z0-9_-]+$`（トークンは base64url の文字だけ）に一致するときだけとする。前方一致では判定しない（`/free-busy/../settings/account` のような値を、ルーターがパスを解決して別の画面へ遷移させないため）。それ以外の値（外部URL・`//` で始まる値・ほかのパス・`..`・`?`・`#` を含む値）は無視し、SPEC-001・SPEC-012 のとおりカレンダー画面へ遷移する
5. ログイン画面の `redirect` が4で従う値のときは、ログイン画面からサインアップ画面へのリンクを `/signup?redirect=<同じ値>` にする。サインアップ画面からログイン画面へのリンクも、サインアップ画面の `redirect` が4で従う値のときは `/login?redirect=<同じ値>` にする（アカウントを持っていない人が、登録後にリンクを探し直さずに空き時間を見られるようにするため）。サインアップ画面で登録に成功したら、`redirect` に4と同じ判定を当て、従う値ならそのパスへ、従わない値・ないときは SPEC-001 のとおりカレンダー画面へ遷移する。SSOでアカウントを登録した場合（`status = "registered"`）は、3のとおり保存したパスへ遷移する

#### 無効なリンクの閲覧

1. 無効にした（削除した）リンク・有効期限を過ぎたリンク・存在しないトークンのリンクを開くと、空き時間を表示せず、見出し「このリンクは無効です」と本文「リンクが無効にされたか、有効期限が過ぎています。発行した人に新しいリンクを依頼してください。」を表示する
2. 発行者が退会したリンクも、存在しないトークンとして同じ表示にする

#### 発行者の退会

1. 発行者が退会すると（SPEC-014 の「退会」）、その発行者の空き時間のリンクをアカウントと同じトランザクションで削除する

### 制約条件

- 空き時間のリンクの発行・一覧・無効化・閲覧は、ログイン中のユーザーだけが行える（PRDの非目標「未ログインの閲覧者への表示」）
- 一覧・無効化の対象はセッションのユーザーが発行したリンクだけとする。他のユーザーのリンクは、存在しないリンクと区別しない（PRDの非機能要件）
- 宛先メモは任意で、0〜50文字とする（前後の空白は除去してから判定する。除去後に空なら未入力として扱う）。文字数は Unicode のコードポイント数で数える（画面・サーバー・DB で同じ単位）
- 期間の開始日・終了日は必須で、リンクのタイムゾーンのローカル日付とする。開始日は発行時点のローカル日付（今日）以降、終了日は開始日以降とし、期間は開始日・終了日を含めて最大60日とする（閲覧時の判定対象の予定の件数を抑え、成功指標「95%以上が1秒以内」を満たすため）
- 曜日は1つ以上選ぶ
- 時間帯は1つの開始時刻・終了時刻で、選んだすべての曜日に共通とする。0:00〜24:00の30分刻みで、開始時刻は終了時刻より前とする
- 時間帯の時刻は、リンクのタイムゾーンの壁時計時刻として扱う。リンクに IANA タイムゾーン名を保存し、閲覧時にサーバーが期間・曜日・時間帯を UTC 区間に展開して予定と突き合わせる（[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md)。[ADR-037](../adr/ADR-037-recurrence-timezone-calculation.md) 決定5 と同じく `time.LoadLocation` + `time/tzdata` を使う）
- サマータイムの切り替えで、ローカル時刻→UTCへの変換が一意に決まらない場合は、次のとおり扱う（[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md)）。Go の `time.Date` はこれらの時刻をゾーンごとに異なる向きに解決するため、そのまま使わない
  - ローカル時刻に存在しない時刻（サマータイムの切り替えでとばされる時刻）に当たった場合は、切り替えの瞬間（とばされた時刻の直後の、存在する最初の時刻）として扱う（例: `America/New_York` の 2027-03-14 の 2:30 は 3:00 EDT（07:00Z）、`America/Santiago` の 2027-09-05 の 0:00 は 1:00（04:00Z））。時間帯は「見せる範囲」なので、切り替え後に実在する時間を範囲から落とさないため。繰り返し予定（SPEC-009）の「切り替え前のオフセットで解釈する」とは異なる
  - ローカル時刻に2回現れる時刻（切り替えで重複する時刻）に当たった場合は、1回目（切り替え前のオフセット）として扱う
  - 時間帯の開始のローカル日付が存在しない日（日付変更線の移動などで飛ばされた日）は、その日の時間帯を展開から除く。24:00 に終わる時間帯で翌日が存在しないことでは除かない
- 上の扱いを、日ごとの時間帯の開始・終了の「ローカル時刻→UTCの変換」に当てる。期間の終了日の翌日 0:00（有効期限の上限）のように1つの時点を求める変換と、24:00 に終わる時間帯（`endMinute = 1440`）の終了（翌日の 0:00）の変換には、存在しない時刻・重複する時刻の扱いだけを当てる。その日付自体が存在しない場合（`Pacific/Apia` の 2011-12-30 など）は、次に存在する日の 0:00 とする
- 変換の結果、ある日の時間帯の開始と終了が同じ時刻になった場合（時間帯の開始・終了がどちらも、とばされる時刻の中か切り替えの瞬間に当たる日。例: `America/New_York` の 2027-03-14 の 2:00〜3:00）は、その日の時間帯を展開から除く
- 時間帯1件の長さに固定の上限は設けない（サマータイムの切り替えの日は1日の長さが地域ごとに変わり、0:00〜24:00の時間帯は 23 時間・25 時間などになるため）
- 有効期限は必須で、発行時点より後、かつ期間の終了日の翌日0:00（リンクのタイムゾーン）以前とする。有効期限ちょうどの時刻は失効扱いとする（有効期限を含まない）
- タイムゾーンは、発行時の端末のタイムゾーンのIANA名（`Intl.DateTimeFormat().resolvedOptions().timeZone`）とし、`time.LoadLocation` で解釈できる1〜100文字の値でなければならない。空文字列と `"Local"` は解釈できても受け付けない（`time.LoadLocation` は `""` を UTC、`"Local"` をサーバーのタイムゾーンとして解釈し、エラーにしないため。繰り返し予定の `NewSeriesTimezone` と同じ）
- 発行後、リンクの期間・曜日・時間帯・有効期限・宛先メモ・タイムゾーンは変更できない。変えたい場合は無効にして発行し直す
- 発行時に、サーバーが期間・曜日・時間帯を展開した結果、「終了が発行時点を分単位に切り上げた時刻より後」かつ「開始が有効期限より前」の時間帯が1件以上なければ発行を拒否する（開いても1件も空き時間を表示できないリンクになるため。閲覧時と同じく、現在時刻は分単位に切り上げて比べる。切り上げずに比べると、17:59:30 に今日だけ・9:00〜18:00 で発行したリンクが、閲覧時には何も表示できない）
- トークンは推測困難なランダム値とし、DBにはハッシュだけを保存する（[ADR-028](../adr/ADR-028-event-share-token.md) と同じ方式）。平文のトークンを含むURLは発行時のレスポンスで一度だけ返す
- 埋まりの判定には、発行者のカレンダー（SPEC-002 `GET /events`）に表示されるすべての予定を使う。自分で作成した予定（繰り返しの各回を含む）と、共有から追加した予定（SPEC-004）を含む
- 閲覧のレスポンスには、枠の開始日時・終了日時・空き/埋まりの区別、日付、発行者の表示名、タイムゾーンだけを含める。予定のID・タイトル・場所・メモ・URL・タグ・件数は含めない（PRDの非機能要件）
- 発行・一覧・閲覧APIで使う「現在時刻」は、リクエストごとにアプリケーション層で1回だけ取得した値をパラメータとして渡し、DB の `NOW()` は使わない（一覧の有効期限の絞り込みと、閲覧の有効期限の判定を同じ時計で行うため）。有効期限の判定（`expires_at > now`）と、各時間帯の可視範囲の判定（`end_at > now`、枠の開始を `now` の分未満切り上げに置き換える）の両方に同じ値を使う
- 発行者がDB上に存在するリンクだけ閲覧できる（発行者が退会したら CASCADE でリンクも消える。PRD成功指標「無効・期限切れのリンクで空き時間を返した件数0件」）
- 閲覧APIのレスポンスは、95%以上のリクエストで1秒以内に返す（PRD成功指標）。既存のHTTPメトリクス（ADR-014・ADR-044）で計測する。1秒以内の割合は `http_request_duration_seconds` を `path`（`/free-busy/{token}`）で絞って求める。無効・期限切れのリンクへのリクエストは `http_requests_total` を `path` と `status`（404・410）で絞った件数で計測する（`http_slo_responses_total` は5xxかそれ以外かだけを数え、パス・ステータスコードを持たないため使わない）。閲覧時の展開は最大60日分（期間の上限）で、予定の取得範囲は展開した最初の時間帯の開始〜最後の時間帯の終了に限る

### エッジケース・境界値

#### 発行

- 宛先メモがちょうど50文字（Unicodeのコードポイント数）→ 発行できる
- 宛先メモが51文字以上 → 入力欄の下に「宛先メモは50文字以内で入力してください。」を表示し、発行しない。入力値は保持する
- 宛先メモが空白だけ → 未入力として発行する
- 開始日または終了日が空 → 空の入力欄の下に「期間を入力してください。」を表示し、発行しない
- 開始日が今日より前 → 開始日の入力欄の下に「開始日は今日以降の日付を指定してください。」を表示し、発行しない（画面・サーバーの両方で判定する。サーバーはリンクのタイムゾーンの現在日付と比較する）
- 開始日が今日 → 発行できる
- 終了日が開始日より前 → 終了日の入力欄の下に「終了日は開始日以降の日付を指定してください。」を表示し、発行しない
- 終了日が開始日と同じ → 発行できる（1日だけの期間）
- 期間がちょうど60日 → 発行できる
- 期間が61日以上 → 期間の入力欄の下に「期間は60日以内で指定してください。」を表示し、発行しない
- 曜日を1つも選ばない → 曜日の下に「曜日を1つ以上選んでください。」を表示し、発行しない
- 期間にサマータイムが始まる日を含み、時間帯がとばされる時刻の中に収まる（例: `America/New_York` の3月の切り替えの日に 2:00〜3:00）→ その日はサーバーの展開で開始・終了がどちらも切り替えの瞬間（3:00 EDT）になり長さ0になるため、その日の時間帯は展開から除く。ほかの日の時間帯は発行する
- 期間にサマータイムが始まる日を含み、時間帯の開始だけがとばされる時刻に当たる（例: `America/New_York` の3月の切り替えの日に 2:30〜3:30）→ その日の時間帯は 3:00〜3:30 EDT（07:00Z〜07:30Z）として展開する（切り替え後に実在する時間は範囲に残す）
- サマータイムで長さ0になる日を除くと、展開した時間帯が1件も残らない、または期間の中に選んだ曜日の日が1日もない（例: 1日だけの期間で、その日の曜日を選んでいない）→ 曜日の下に「期間の中に、選んだ曜日の日がありません。」を表示し、発行しない
- 時間帯の開始時刻が終了時刻以降 → 時間帯の下に「終了時刻は開始時刻より後を指定してください。」を表示し、発行しない
- 時間帯が0:00〜24:00 → 発行できる（その日すべて）
- 期間にサマータイムが終わる日を含み、時間帯が0:00〜24:00 → 発行できる。その日の時間帯は、サーバーの展開でその日の長さ（例: 1時間ずれる地域では25時間）のUTC時間帯になる
- 期間に、リンクのタイムゾーンで「翌日0:00が存在しない日」を含む（例: Santiago のサマータイム開始で、ある日の0:00から1:00に飛ぶ）→ サーバーはその0:00を切り替えの瞬間（1:00）として扱う。前の日の時間帯の終了が 24:00 のときは、その日の最後の枠を「24:00」と表示する（閲覧画面は閲覧APIが返す `endMinute` で判定する）。0:00に始まる時間帯は、その日は1:00から始まる
- 展開したすべての時間帯の終了が発行時点を分単位に切り上げた時刻以前（例: 15:00に、今日だけ・9:00〜10:00で発行。17:59:30 に、今日だけ・9:00〜18:00で発行）または開始が有効期限以降 → 時間帯の下に「期間と時間帯の中に、これから先の時間がありません。」を表示し、発行しない
- 有効期限が空 → 「有効期限を入力してください。」を表示し、発行しない
- 有効期限が現在時刻以前 → 有効期限の下に「有効期限は現在より後の日時を指定してください。」を表示し、発行しない
- 有効期限が期間の終了日の翌日0:00より後 → 有効期限の下に「有効期限は期間の終了日の翌日0:00までの日時を指定してください。」を表示し、発行しない
- 有効期限がちょうど期間の終了日の翌日0:00 → 発行できる
- 有効期限を編集していない状態で終了日を変えた → 有効期限の初期値を「新しい終了日の翌日0:00」に自動更新する。有効期限をユーザーが編集した後は自動更新しない
- 入力欄のエラーは、該当する入力欄をすべて同時に表示する。入力値はすべて保持する
- 別のタブ・端末で発行してから、この画面で発行した → 発行自体は成功する。一覧には、再読み込みするまで別のタブ・端末で発行したリンクは表示されない
- 画面を開いたまま日付が変わってから発行した → 画面・サーバーのどちらも発行時点のリンクのタイムゾーンの現在日付で判定し、開始日が今日より前ならエラーを表示する
- 端末のタイムゾーンを `Intl.DateTimeFormat().resolvedOptions().timeZone` で取得できなかった → ダイアログ内に「タイムゾーンを判別できなかったため、発行できませんでした。」を表示し、発行しない（サーバーへは送らない）
- 端末のタイムゾーン名をサーバーが `time.LoadLocation` で解釈できない（埋め込み `time/tzdata` にない名前）、空文字列・100 文字を超える・`"Local"` → 400 `VALIDATION_ERROR`（`details[].code = INVALID_TIMEZONE`）。入力欄に対応しないエラーのため、ダイアログ内に「リンクを発行できませんでした。入力内容と端末の日時を確認して、再度お試しください。」を表示する
- 発行APIが400を返し、`details[].code` に入力欄に対応しないもの（`INVALID_TIMEZONE`・`INVALID_WEEKDAYS`）を含む、または `details` のない 400 → 入力欄に対応する `details` は、画面の判定では通った場合（端末の時計がずれている場合など）も、API設計の対応表のとおりその入力欄の下に表示し、それ以外（`details` のない 400 を含む）はダイアログ内に「リンクを発行できませんでした。入力内容と端末の日時を確認して、再度お試しください。」を表示する。ダイアログは開いたまま入力値を保持する
- 発行APIがサーバーエラー（5xx）・ネットワークエラーで失敗した → ダイアログ内に「リンクを発行できませんでした。時間をおいて再度お試しください。」を表示し、ダイアログは開いたまま入力値を保持する
- 発行APIが401を返した（別の端末でログアウトした・退会した）→ SPEC-001の「未ログイン時のアクセス」と同じくログイン画面へ遷移する
- クリップボードへのコピーに失敗した → 「コピー」ボタンの下に「コピーできませんでした。URLを選択してコピーしてください。」を表示する。URLの入力欄はそのまま表示する

#### 一覧・無効化

- 一覧の取得に失敗した（5xx・ネットワークエラー）→ 一覧の位置に「空き時間のリンクを取得できませんでした。」と「再読み込み」ボタンを表示する。「再読み込み」で取得し直す。「リンクを発行」ボタンは表示したままにする
- 一覧を表示した後に有効期限を過ぎたリンク → 再読み込みするまで一覧に残る。「無効にする」をクリックすると削除する（有効期限を過ぎたリンクも削除できる）
- 別のタブ・端末ですでに無効にしたリンクを無効にした → サーバーは404を返す。画面はダイアログを閉じて一覧から行を取り除き、トースト「リンクを無効にしました」を表示する（結果としてリンクが無効になっているため）
- 無効化APIがサーバーエラー（5xx）・ネットワークエラーで失敗した → ダイアログ内に「リンクを無効にできませんでした。時間をおいて再度お試しください。」を表示し、ダイアログは開いたままにする
- 一覧・無効化APIが401を返した → ログイン画面へ遷移する

#### 閲覧

- 有効期限ちょうどの時刻に開いた → 無効なリンクとして表示する
- 有効期限の直前に開いて表示した後に有効期限を過ぎた → 表示中の空き時間はそのまま残す。再読み込みすると無効なリンクとして表示する
- 表示中に発行者が予定を追加・変更・削除した、またはリンクが無効にされた → 再読み込みするまで表示は変わらない。再読み込みで最新の予定・リンクの状態から判定する
- 予定が時間帯の一部とだけ重なる（例: 時間帯9:00〜18:00に8:00〜10:00の予定）→ 時間帯の中の重なる部分（9:00〜10:00）だけを埋まりとする
- 予定が時間帯の開始時刻ちょうどに終わる（例: 時間帯9:00〜18:00に8:00〜9:00の予定）→ 重ならないため埋まりにしない
- 予定が日をまたぐ（例: 22:00〜翌1:00、時間帯0:00〜24:00）→ それぞれの日の時間帯の中で重なる部分を埋まりとする
- 予定の開始日時・終了日時が分単位でない（秒を含む）→ 埋まりの枠の開始は分未満を切り捨て、終了は分未満を切り上げる。枠の時刻は分単位で返す
- 予定の時間の間隔が1分未満で隣接しない（例: 10:00〜11:00 と 11:00:30〜12:00）→ 上の切り捨て・切り上げで重なるため、1つの埋まり（10:00〜12:00）にまとめる
- 時間帯の中がすべて予定で埋まっている → その日は時間帯全体を1つの「埋まり」の枠で表示する
- 時間帯の中に予定がない → その日は時間帯全体を1つの「空き」の枠で表示する
- 共有から追加した予定の共有元が削除された・追加を取り消した → その予定は発行者のカレンダーに表示されないため、埋まりにしない（SPEC-004）
- 繰り返し予定の回を削除した（除外日）→ その回は存在しないため、埋まりにしない（SPEC-009）
- 発行後にリンクのタイムゾーンのサマータイム規則が変わった → 閲覧時はサーバーが新しい規則で期間・曜日・時間帯を展開し直す（規則の変更に追従する。[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md) の悪い影響）
- 閲覧中の端末のブラウザが、リンクのタイムゾーン名を `Intl.DateTimeFormat` で解釈できない（`RangeError` を投げる）→ 日付・時刻をすべて端末のタイムゾーンで表示し、画面の見出しの下に「このリンクは {timezone} で発行されていますが、お使いの環境で解釈できないため端末のタイムゾーンで表示しています。」を表示する。日ごとの一覧は `days[].date` ではなく、各枠の UTC の開始・終了を端末のタイムゾーンに直した日付でまとめ直す。端末のタイムゾーンで0:00をまたぐ枠は、0:00で2つに分けてそれぞれの日に表示する。24:00の表示の規則（`endMinute` による判定）は使わず、終了が端末のタイムゾーンで翌日0:00に当たる枠だけ「24:00」と表示する（日付と時刻のタイムゾーンを混ぜないため）
- 閲覧APIがサーバーエラー（5xx）・ネットワークエラーで失敗した → 「空き時間を取得できませんでした。」と「再読み込み」ボタンを表示する。「再読み込み」で取得し直す
- 閲覧APIが401を返した（ログイン中に別の端末でログアウトした場合を含む）→ ログイン画面（`/login?redirect=/free-busy/{token}`）へ遷移する
- トークンの形式が不正（空・長すぎる・使えない文字を含む）→ 存在しないトークンと同じく無効なリンクとして表示する

#### 未ログインでの閲覧

- ログイン画面・サインアップ画面の `redirect` が `^/free-busy/[A-Za-z0-9_-]+$` に一致しない（`https://example.com`・`//example.com`・`/settings/account`・`/free-busy/../settings/account`・`/free-busy/abc?x=1` など）→ `redirect` を無視し、ログイン後・登録後はカレンダー画面へ遷移する。ログイン画面とサインアップ画面の間のリンクにも引き継がない
- ログイン後に開いたリンクが無効だった（ログイン中に有効期限を過ぎた・無効にされた）→ 無効なリンクとして表示する
- ログイン画面でログインに失敗した → SPEC-001・SPEC-011 のとおりエラーを表示し、`redirect` はURLに残したままにする
- サインアップ画面で登録に失敗した（メールアドレスの重複など）→ SPEC-001 のとおりエラーを表示し、`redirect` はURLに残したままにする
- SSOでIdPへ遷移した後、IdPでキャンセルした（`error=access_denied`）→ SPEC-012 のとおりメッセージを出さずにログイン画面へ遷移する。保存した遷移先のパスがあれば `/login?redirect=<パス>` へ遷移し、次のログインで `redirect` に従う。`sessionStorage` のパスは `/sso/callback` の表示時に削除済みのため、残らない
- SSOでログインした結果が連携待ち（`status = "link_required"`）→ SPEC-012 のとおり連携画面へ遷移する。保存した遷移先のパスは `/sso/callback` の表示時に削除済みのため、連携後はカレンダー画面へ遷移する
- SSOのコールバックAPIがエラー（400・409・502・500）を返した・通信に失敗した、またはIdPが `access_denied` 以外の `error` を返した → SPEC-012 のとおりログイン画面にエラーを表示する。保存した遷移先のパスがあれば `/login?redirect=<パス>` へ遷移する
- IdPの画面から戻らずに離れた → 保存した遷移先のパスは、`/sso/callback` の表示時に削除するか、次に「SSOでログイン」を選んだときに削除するため、後の関係ないログインの遷移先にはならない
- すでにログイン中のユーザーがログイン画面を `redirect` 付きで開いた → ほかのログイン画面の表示と同じくログイン画面を表示し、ログインに成功したら `redirect` に従う

#### 他の仕様書の機能との組み合わせ

- 発行者が退会した後にリンクを開いた → 退会でリンクも削除されているため、無効なリンクとして表示する
- 閲覧者が退会したユーザーのセッションで開いた → セッションが無効なため401になり、ログイン画面へ遷移する
- 発行者が他のユーザーに共有した予定（SPEC-004）→ 発行者自身の予定として埋まりにする。その予定を追加した他のユーザーのリンクでも、そのユーザーの埋まりになる
- 閲覧者が発行者の予定を共有から追加していた → 閲覧者への表示は変わらない（発行者の予定の中身は表示しない）

## 設計

### ドメインモデル

- `FreeBusyLink`（エンティティ・集約ルート）— 空き時間のリンク1件を表す。`Event` 集約とは別集約で、発行者ID・トークンハッシュ・宛先メモ・期間（開始日・終了日、リンクのタイムゾーンのローカル日付）・曜日・時間帯（開始分・終了分、リンクのタイムゾーンの壁時計時刻）・タイムゾーン（IANA名）・有効期限（UTC）・発行日時を持つ。用語・ビジネスルールは [FreeBusyLink ドメイン](../domain/freebusylink.md) を参照
- トークンの生成・保存方式（32バイト `crypto/rand` + base64url / DBはSHA-256ハッシュのみ）: [ADR-028](../adr/ADR-028-event-share-token.md) と同じ方式を使う
- 期間・曜日・時間帯のUTC展開はサーバーが発行時（検証）・閲覧時（埋まり判定）に行う。タイムゾーン名は `time.LoadLocation` で解釈する（埋め込み `time/tzdata`、[ADR-037](../adr/ADR-037-recurrence-timezone-calculation.md) 決定5）。サマータイムで一意に決まらないローカル時刻の扱いは、制約条件のとおり（存在しない時刻は切り替えの瞬間、重複する時刻は1回目）とし、繰り返し予定の `atWallClock`（`apps/backend/domain/recurringeventseries/expand.go`）と同じく `ZoneBounds` で切り替えの瞬間を求めて変換する。この方針は [ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md) で ADR-037 の範囲を本仕様に広げる判断として記録する
- 埋まり判定に使う予定: 発行者のカレンダー（[SPEC-002](./SPEC-002-calendar-view.md) `GET /events`）に出る予定、すなわち発行者自身の予定（繰り返しの各回を含む）と、共有から追加した予定（[SPEC-004](./SPEC-004-event-sharing.md)）を対象とする。既存 `apps/backend/db/queries/event.sql` の `ListEventsWithTagsByUserAndDateRange` と同じ UNION 構成で取得し、タイトル・メモ・場所・URL・タグ・シリーズ情報は読み出さず、`start_at`・`end_at` だけを使う（PRDの非機能要件）

### DB設計

| テーブル | カラム | 型 | 制約 | 備考 |
|---|---|---|---|---|
| free_busy_links | id | UUID | PRIMARY KEY, DEFAULT `uuid_generate_v4()` | リンクID。`DELETE /free-busy-links/{id}` のパスパラメータに使う |
| free_busy_links | user_id | UUID | NOT NULL, REFERENCES `users(id)` ON DELETE CASCADE | 発行者。退会でリンクも削除（[SPEC-014](./SPEC-014-account-management.md) 退会） |
| free_busy_links | token_hash | TEXT | NOT NULL, UNIQUE | 平文トークンの SHA-256（[ADR-028](../adr/ADR-028-event-share-token.md) と同じパターン）。平文トークンは保存しない |
| free_busy_links | recipient_note | TEXT | NOT NULL, DEFAULT `''` | 宛先メモ。前後の空白を除去した値。未入力は空文字列。長さ上限はアプリケーション層で検証（Unicode のコードポイント数で 50 まで）。型は、既存のテーブルの自由入力の文字列（`users.display_name`・`events.title` など）と同じく TEXT とし、長さは下のチェック制約で制限する |
| free_busy_links | start_date | DATE | NOT NULL | 期間の開始日（リンクのタイムゾーンのローカル日付） |
| free_busy_links | end_date | DATE | NOT NULL | 期間の終了日（同上） |
| free_busy_links | weekday_mask | SMALLINT | NOT NULL | 選択した曜日のビットマスク。`bit 0 = 月`〜`bit 6 = 日`。1件以上選択する制約条件を満たすため1〜127 |
| free_busy_links | start_minute | SMALLINT | NOT NULL | 時間帯の開始（0:00 を基準にした分）。0〜1410、30 の倍数 |
| free_busy_links | end_minute | SMALLINT | NOT NULL | 時間帯の終了（分）。30〜1440、30 の倍数 |
| free_busy_links | timezone | TEXT | NOT NULL | 発行時の端末のIANAタイムゾーン名。`time.LoadLocation` で解釈できる、`"Local"` 以外の値（検証はアプリケーション層。[ADR-019](../adr/ADR-019-enum-management.md) に合わせDBには値域の制約を置かない） |
| free_busy_links | expires_at | TIMESTAMPTZ | NOT NULL | 有効期限（UTC、[ADR-036](../adr/ADR-036-api-datetime-utc.md)）。`expires_at` ちょうどの時刻は失効扱い |
| free_busy_links | created_at | TIMESTAMPTZ | NOT NULL, DEFAULT `NOW()` | 発行日時。発行APIは、検証に使った現在時刻（アプリケーション層で取得した `now`）を明示して入れる（DEFAULT は直接の INSERT に備えたもの） |
| free_busy_links | （チェック制約） | - | CHECK (`end_date >= start_date AND end_date - start_date <= 59`) | 期間は1日以上60日以下（開始日・終了日を含む） |
| free_busy_links | （チェック制約） | - | CHECK (`weekday_mask BETWEEN 1 AND 127`) | 曜日を1つ以上選ぶ |
| free_busy_links | （チェック制約） | - | CHECK (`start_minute >= 0 AND end_minute <= 1440 AND start_minute < end_minute AND start_minute % 30 = 0 AND end_minute % 30 = 0`) | 時間帯は 0:00〜24:00 の 30 分刻みで、開始 < 終了 |
| free_busy_links | （チェック制約） | - | CHECK (`char_length(recipient_note) <= 50`) | 宛先メモの長さ。`char_length` は PostgreSQL では文字数（Unicode コードポイント数）で数える |
| free_busy_links | （チェック制約） | - | CHECK (`char_length(timezone) BETWEEN 1 AND 100`) | タイムゾーン名の長さ（内容の妥当性はアプリケーション層で検証） |
| free_busy_links | （インデックス） | - | `idx_free_busy_links_user_id_created_at` on (`user_id`, `created_at` DESC) | 発行者単位の一覧（有効期限内を `WHERE expires_at > :now` で絞ったうえで `created_at` 降順）に使う |

- 無効化は `DELETE FROM free_busy_links WHERE id = ? AND user_id = ?` による物理削除とし、論理削除フラグは持たない（無効化は元に戻せないため。基本フロー「空き時間のリンクの無効化」）
- 期限切れの `free_busy_links` の削除バッチは本仕様ではスコープ外とし、別Issueで扱う（レコードは有効期限で自然に無効化されるため、当面は蓄積量が運用上問題になる規模にはならない）
- Command系（発行・無効化）は [ADR-022](../adr/ADR-022-cqrs.md) の論理CQRS方針に沿って Query系（一覧・閲覧）と分離する。書き込みは [ADR-024](../adr/ADR-024-transaction-management.md)・[ADR-047](../adr/ADR-047-repository-writes-require-transaction.md) の方針どおり `TransactionManager.RunInTx` の中で行う
- `weekday_mask` のビットは、ドメイン層の `Weekday` 値オブジェクトで月（`bit 0`）〜日（`bit 6`）にマッピングする。API の `weekdays` は1（月）〜7（日）の整数配列で表し、ドメインと DB の境界で変換する

### API設計

エラーレスポンスの共通構造（`code` / `message` / `details`）は [ADR-013](../adr/ADR-013-api-error-structure.md) を参照。日時の形式とタイムゾーンの扱いは [ADR-036](../adr/ADR-036-api-datetime-utc.md)（発行APIが期間・時間帯をローカルの値で受け取るのは、[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md) の決定8による例外）、タイムゾーン名の解釈は [ADR-037](../adr/ADR-037-recurrence-timezone-calculation.md)・[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md) を参照。

| メソッド | パス | 認証 | リクエスト | レスポンス | エラー（HTTPステータス） |
|---|---|---|---|---|---|
| POST | /free-busy-links | セッションCookie（必須） | `recipientNote?` / `startDate` / `endDate` / `weekdays` / `startMinute` / `endMinute` / `timezone` / `expiresAt` | 201 `FreeBusyLinkWithToken` | 400 `VALIDATION_ERROR` / 401 `UNAUTHORIZED` / 500 `INTERNAL_ERROR` |
| GET | /free-busy-links | セッションCookie（必須） | なし | 200 `{ links: FreeBusyLinkSummary[] }` | 401 `UNAUTHORIZED` / 500 `INTERNAL_ERROR` |
| DELETE | /free-busy-links/{id} | セッションCookie（必須） | なし | 204 | 400 `VALIDATION_ERROR` / 401 `UNAUTHORIZED` / 404 `NOT_FOUND` / 500 `INTERNAL_ERROR` |
| GET | /free-busy/{token} | セッションCookie（必須。`RequireAuth`） | なし | 200 `FreeBusyAvailability` | 401 `UNAUTHORIZED` / 404 `NOT_FOUND` / 410 `GONE` / 500 `INTERNAL_ERROR` |

発行者用のエンドポイントは `/free-busy-links`、閲覧用のエンドポイントは `/free-busy/{token}` に分ける（SPEC-004 の `/events/{id}/shares`（発行者）と `/shares/{token}`（閲覧者）を分けるスタイルに合わせる）。画面からは他のAPIと同じく `/api` の接頭辞を付けて呼ぶ（`/api/free-busy/{token}`）ため、SPAの閲覧ルート `/free-busy/{token}` とは衝突しない。閲覧画面はログイン必須画面の共通確認（`_authenticated`）の外に置き、401は閲覧APIが返して画面が `redirect` 付きでログイン画面へ遷移する。

#### POST /free-busy-links

発行ダイアログの「発行」ボタンから送る。入力値をそのまま送り、サーバーが `timezone` を `time.LoadLocation` で解釈して期間・曜日・時間帯を UTC に展開・検証する。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| cookie | session_id | string | 必須 | 平文のセッショントークン | `RequireAuth` ミドルウェアが検証する |
| body | recipientNote | string | 任意 | 前後の空白を除去したうえで Unicode のコードポイント数で 0〜50 文字 | 宛先メモ。省略・空・空白のみは空文字列として保存する |
| body | startDate | string(date) | 必須 | `YYYY-MM-DD`。`timezone` のローカル日付で、発行時点の今日以降 | 期間の開始日 |
| body | endDate | string(date) | 必須 | `YYYY-MM-DD`。`startDate` 以降、かつ `startDate` と `endDate` を含めて最大 60 日 | 期間の終了日 |
| body | weekdays | integer[] | 必須 | 1〜7（1 = 月〜7 = 日）の整数の配列、1 件以上、重複なし | 対象とする曜日 |
| body | startMinute | integer | 必須 | 0〜1410、30 の倍数、`endMinute` より小さい | 時間帯の開始（0:00 を基準にした分） |
| body | endMinute | integer | 必須 | 30〜1440、30 の倍数、`startMinute` より大きい | 時間帯の終了（0:00 を基準にした分） |
| body | timezone | string | 必須 | 1〜100 文字。`time.LoadLocation` で解釈できる IANA タイムゾーン名。`"Local"` は不可 | 発行時の端末のタイムゾーン |
| body | expiresAt | string(date-time) | 必須 | RFC 3339、末尾 `Z`（[ADR-036](../adr/ADR-036-api-datetime-utc.md)）。発行時点より後、かつ `endDate` の翌日 0:00（`timezone`）以前 | 有効期限（UTC） |

- 「`startDate` が今日以降か」「`expiresAt` が期間の終了日の翌日 0:00 以前か」は、サーバーが `timezone` で解釈して判定する（画面も同じ判定をして入力欄にエラーを出すが、最終判定はサーバー）
- サーバーは期間・曜日・時間帯を `timezone` で展開し、「終了が発行時点を分単位に切り上げた時刻より後」かつ「開始が `expiresAt` より前」の時間帯が1件以上なければ 400 を返す（開いても1件も空き時間を表示できないリンクを作らせないため）
- 「ローカル時刻→UTCの変換」はすべて、制約条件のサマータイムの扱いに従う（存在しない時刻は切り替えの瞬間、重複する時刻は1回目、時間帯の開始の日付が存在しない日はその日を除く）

##### レスポンス（201 Created）

| フィールド | 型 | null許容 | 説明 |
|---|---|---|---|
| id | string(uuid) | 否 | リンクID。「無効にする」で `DELETE /free-busy-links/{id}` に使う |
| url | string | 否 | 閲覧URLのパス（`/free-busy/{token}` 形式）。クライアントは `window.location.origin` を前置して完全URLを組み立てる。平文トークンを含むため、レスポンスでのみ返し、以降 DB からは取り出せない |
| recipientNote | string | 否（未入力時は空文字列） | 保存した宛先メモ |
| startDate | string(date) | 否 | 保存した期間の開始日 |
| endDate | string(date) | 否 | 保存した期間の終了日 |
| weekdays | integer[] | 否 | 保存した曜日。1 = 月〜7 = 日の昇順 |
| startMinute | integer | 否 | 保存した時間帯の開始（分） |
| endMinute | integer | 否 | 保存した時間帯の終了（分） |
| timezone | string | 否 | 保存した IANA タイムゾーン名 |
| expiresAt | string(date-time) | 否 | 保存した有効期限（UTC） |
| createdAt | string(date-time) | 否 | 発行日時（UTC） |

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 400 | VALIDATION_ERROR | - | リクエストボディが JSON としてデコードできない、または必須フィールドが欠落している、または `expiresAt` が RFC 3339・末尾 `Z` でない |
| 400 | VALIDATION_ERROR | NOTE_TOO_LONG | `recipientNote` が前後の空白を除去した後に Unicode のコードポイント数で 50 を超える |
| 400 | VALIDATION_ERROR | START_DATE_PAST | `startDate` が `timezone` の今日より前 |
| 400 | VALIDATION_ERROR | END_BEFORE_START | `endDate` が `startDate` より前 |
| 400 | VALIDATION_ERROR | PERIOD_TOO_LONG | 期間（`startDate`〜`endDate`、両端を含む）が 60 日を超える |
| 400 | VALIDATION_ERROR | NO_MATCHING_DAY | 期間・曜日・時間帯を展開した結果が0件（期間の中に `weekdays` の日がない、またはサマータイムで長さ0になる日・存在しない日を除くと残らない） |
| 400 | VALIDATION_ERROR | NO_FUTURE_WINDOW | 展開した結果は1件以上あるが、「終了が発行時点を分単位に切り上げた時刻より後」かつ「開始が `expiresAt` より前」のものが1件もない |
| 400 | VALIDATION_ERROR | INVALID_TIMEZONE | `timezone` が空、100 文字を超える、`"Local"`、または `time.LoadLocation` で解釈できない |
| 400 | VALIDATION_ERROR | NO_WEEKDAY_SELECTED | `weekdays` が空 |
| 400 | VALIDATION_ERROR | INVALID_WEEKDAYS | `weekdays` が 1〜7 以外の値・重複を含む（画面の操作では起きないため、入力欄に対応しないエラーとして扱う） |
| 400 | VALIDATION_ERROR | INVALID_TIME_WINDOW | `startMinute`・`endMinute` が 0〜1440 の 30 分刻みでない、または `startMinute >= endMinute` |
| 400 | VALIDATION_ERROR | EXPIRES_AT_NOT_IN_FUTURE | `expiresAt` が発行時点以前 |
| 400 | VALIDATION_ERROR | EXPIRES_AT_AFTER_PERIOD | `expiresAt` が `endDate` の翌日 0:00（`timezone`）より後 |
| 401 | UNAUTHORIZED | - | `RequireAuth` がセッションを解決できない |
| 500 | INTERNAL_ERROR | - | 想定外のサーバーエラー |

- 400 系の各種エラーは、該当するすべての `details[]` を同じレスポンスで返す（詳細仕様「入力欄のエラーは、該当する入力欄をすべて同時に表示する」）
- 画面は `details[].code` ごとに、次の入力欄の下に、詳細仕様のエッジケースと同じ文言を表示する。`NOTE_TOO_LONG` → 宛先メモ、`START_DATE_PAST` → 開始日、`END_BEFORE_START` → 終了日、`PERIOD_TOO_LONG` → 期間、`NO_WEEKDAY_SELECTED`・`NO_MATCHING_DAY` → 曜日、`INVALID_TIME_WINDOW`・`NO_FUTURE_WINDOW` → 時間帯、`EXPIRES_AT_NOT_IN_FUTURE`・`EXPIRES_AT_AFTER_PERIOD` → 有効期限。`INVALID_TIMEZONE`・`INVALID_WEEKDAYS` と `details` のない 400 は、入力欄に対応しないエラーとしてダイアログ内に共通メッセージを表示する
- `details` のない 400（JSON デコード失敗など）・入力欄に対応しない `details` は、画面がダイアログ内に共通メッセージを表示する（詳細仕様エッジケース参照）

##### 処理順序（要点）

1. Cookie `session_id` から現在のセッションとユーザーを解決する（未解決は 401 `UNAUTHORIZED`）
2. リクエストボディを受け取り、JSON のデコード・必須フィールド・各フィールドの型だけを検証する。失敗したら `details` のない 400 を返す。値の範囲は5でまとめて検証する（範囲のエラーを入力欄ごとに表示できるようにするため）
3. `timezone` が空・100 文字を超える・`"Local"` のときは `time.LoadLocation` を呼ばない（`time.LoadLocation` は `""` を UTC、`"Local"` をサーバーのタイムゾーンとして解釈し、エラーにしないため）。それ以外は `time.LoadLocation` で解釈する。どちらの場合も、受け付けない値・解釈に失敗した値は `INVALID_TIMEZONE` を `details[]` に追加し、以降の `timezone` が要るエラー判定は飛ばす
4. アプリケーション層で現在時刻 `now` を1回取得し、以降のすべての判定（「今日」・`expiresAt` の有効性・展開した時間帯の過去判定）に同じ値を使う
5. 検出可能なエラーをすべて `details[]` にまとめ、1件以上あれば 400 を返す
   - 範囲のエラー（`START_DATE_PAST`・`END_BEFORE_START`・`PERIOD_TOO_LONG`・`NO_WEEKDAY_SELECTED`・`INVALID_WEEKDAYS`・`INVALID_TIME_WINDOW`・`EXPIRES_AT_NOT_IN_FUTURE`・`EXPIRES_AT_AFTER_PERIOD`・`NOTE_TOO_LONG`）
   - 3が成功し、かつ `END_BEFORE_START`・`PERIOD_TOO_LONG`・`NO_WEEKDAY_SELECTED`・`INVALID_WEEKDAYS`・`INVALID_TIME_WINDOW` のどれもなければ、期間・曜日・時間帯を `timezone` で UTC に展開する（展開の前提が成り立たないときに、`NO_MATCHING_DAY` を重ねて返さないため）。展開した結果が0件なら `NO_MATCHING_DAY` を、1件以上あり、`EXPIRES_AT_NOT_IN_FUTURE`・`EXPIRES_AT_AFTER_PERIOD` がなく、「終了が `nowCeil`（`now` の分未満を切り上げた時刻。閲覧の手順7と同じ）より後」かつ「開始が `expiresAt` より前」の時間帯が0件なら `NO_FUTURE_WINDOW` を追加する
6. `token = base64url(crypto/rand.Read(32))`、`tokenHash = sha256(token)` を生成する
7. `TransactionManager.RunInTx`（[ADR-024](../adr/ADR-024-transaction-management.md)・[ADR-047](../adr/ADR-047-repository-writes-require-transaction.md)）の中で `INSERT INTO free_busy_links (...)` を実行し COMMIT して 201 を返す。平文の `token` はレスポンスでのみ返す

#### GET /free-busy-links

「空き時間の共有」画面が、表示時・再読み込み時に呼ぶ。セッションのユーザーが発行し、かつ有効期限内のリンクだけを、発行日時の新しい順で返す。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| cookie | session_id | string | 必須 | 平文のセッショントークン | `RequireAuth` が検証する |

##### レスポンス（200 OK）

| フィールド | 型 | null許容 | 説明 |
|---|---|---|---|
| links | array | 否（0 件のときは空配列） | 有効なリンクの一覧。`createdAt` の降順 |
| links[].id | string(uuid) | 否 | リンクID |
| links[].recipientNote | string | 否（未入力時は空文字列） | 保存した宛先メモ |
| links[].startDate | string(date) | 否 | 期間の開始日 |
| links[].endDate | string(date) | 否 | 期間の終了日 |
| links[].weekdays | integer[] | 否 | 保存した曜日。1 = 月〜7 = 日の昇順 |
| links[].startMinute | integer | 否 | 時間帯の開始（分） |
| links[].endMinute | integer | 否 | 時間帯の終了（分） |
| links[].timezone | string | 否 | 保存した IANA タイムゾーン名 |
| links[].expiresAt | string(date-time) | 否 | 有効期限（UTC） |
| links[].createdAt | string(date-time) | 否 | 発行日時（UTC） |

- 平文トークンと閲覧URLは返さない（制約条件「平文のトークンを含むURLは発行時のレスポンスで一度だけ返す」）
- 有効期限を過ぎたリンクは返さない（`WHERE expires_at > :now`。`:now` はアプリケーション層で1回だけ取得した現在時刻で、DB の `NOW()` は使わない。詳細仕様「有効期限を過ぎていないリンクだけを、発行日時の新しい順に表示する」）

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 401 | UNAUTHORIZED | - | `RequireAuth` がセッションを解決できない |
| 500 | INTERNAL_ERROR | - | 想定外のサーバーエラー |

#### DELETE /free-busy-links/{id}

「無効にする」の確認ダイアログの「無効にする」ボタンから送る。期限切れのリンクも削除できる（詳細仕様エッジケース「一覧を表示した後に有効期限を過ぎたリンク」）。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| cookie | session_id | string | 必須 | - | `RequireAuth` が検証する |
| path | id | string(uuid) | 必須 | UUID 形式 | 削除するリンクID |

##### レスポンス（204 No Content）

ボディなし。

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 400 | VALIDATION_ERROR | - | path `id` が UUID として解釈できない |
| 401 | UNAUTHORIZED | - | `RequireAuth` がセッションを解決できない |
| 404 | NOT_FOUND | - | 指定した ID のリンクが存在しない、またはセッションのユーザーが発行したものではない（詳細仕様「他のユーザーのリンクは、存在しないリンクと区別しない」、エッジケース「別のタブ・端末ですでに無効にしたリンクを無効にした」） |
| 500 | INTERNAL_ERROR | - | 想定外のサーバーエラー |

##### 処理順序（要点）

1. Cookie `session_id` から現在のユーザーを解決する（未解決は 401）
2. path `id` を UUID として解釈する（失敗は 400）
3. `RunInTx` の中で `DELETE FROM free_busy_links WHERE id = ? AND user_id = ? RETURNING id` を実行する。削除 0 行なら ROLLBACK して 404
4. COMMIT して 204

#### GET /free-busy/{token}

SPA の空き時間表示画面（`/free-busy/{token}`）が、表示時・再読み込み時に呼ぶ。サーバーが保存済みのリンクのタイムゾーンで期間・曜日・時間帯を UTC に展開し、発行者の予定と突き合わせて返す。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| cookie | session_id | string | 必須 | 平文のセッショントークン | `RequireAuth` が検証する。未ログインは 401。フロントは 401 を受けて `/login?redirect=/free-busy/{token}` へ遷移する |
| path | token | string | 必須 | - | 平文の閲覧トークン |

トークンの形式（空・長すぎる・使えない文字を含む）は個別に検証せず、`sha256(token)` でそのまま照合する。一致しなければ 404 を返す（詳細仕様エッジケース「トークンの形式が不正 → 存在しないトークンと同じく無効なリンクとして表示する」）。

##### レスポンス（200 OK）

| フィールド | 型 | null許容 | 説明 |
|---|---|---|---|
| publisherDisplayName | string | 否 | 発行者の表示名（`users.display_name`） |
| timezone | string | 否 | リンクのタイムゾーン（IANA 名）。画面は「時刻は{timezone}で表示しています。」と各枠の日付の表示に使う |
| startMinute | integer | 否 | リンクの時間帯の開始（0:00 を基準にした分） |
| endMinute | integer | 否 | リンクの時間帯の終了（0:00 を基準にした分）。`1440` のとき、画面は各日の最後の枠の終了を「24:00」と表示する（詳細仕様「空き時間の閲覧」） |
| days | array | 否（0 件のときは空配列） | 日ごとの枠の一覧。`days[].date` の昇順 |
| days[].date | string(date) | 否 | リンクのタイムゾーンのローカル日付（`YYYY-MM-DD`）。期間内で `weekdays` に該当し、UTC展開したあとサマータイムで長さ0にならず、閲覧時点を分単位に切り上げた時刻（`nowCeil`）より後に終わる日だけを含める |
| days[].slots | array | 否（1 件以上） | その日の時間帯を区切った枠。`slots[].startAt` の昇順。隣接・重複する「埋まり」は1つの枠にまとめる |
| days[].slots[].startAt | string(date-time) | 否 | 枠の開始（UTC）。閲覧時点をまたぐ枠は開始を閲覧時点（分未満を切り上げ）に置き換える |
| days[].slots[].endAt | string(date-time) | 否 | 枠の終了（UTC）。`startAt < endAt` |
| days[].slots[].status | string | 否 | `"free"` または `"busy"`（[ADR-019](../adr/ADR-019-enum-management.md) の方針でアプリケーション層の定数で管理） |

- 予定の ID・タイトル・場所・メモ・URL・タグ・件数はレスポンスに含めない（PRD の非機能要件・制約条件）
- 空き時間は、リクエストを受けた時点の予定から判定する。発行後に追加・変更・削除した予定も反映する
- 閲覧時点より前の枠は返さない。閲覧時点をまたぐ枠は `startAt` を閲覧時点（分未満を切り上げ）に置き換える。切り上げで `startAt == endAt` となる枠は返さない。枠が 0 件になった日は `days` に含めない
- 予定の秒を含む日時は、埋まりの枠の開始を分未満切り捨て、終了を分未満切り上げにそろえてから「隣接・重複する埋まりの合算」を行う（詳細仕様エッジケース「予定の開始日時・終了日時が分単位でない」「予定の時間の間隔が1分未満で隣接しない」）

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 401 | UNAUTHORIZED | - | `RequireAuth` がセッションを解決できない（未ログイン・セッション無効）。フロントは `/login?redirect=/free-busy/{token}` へ遷移する |
| 404 | NOT_FOUND | - | `sha256(token)` に一致するリンクが存在しない（未発行・無効化で削除済み・トークンの形式不正）、または発行者が存在しない（退会で CASCADE 削除済み。通常は起きないがレアケース）。4つのケースを区別せず同一の `message` を返す（計測はステータスコード別の件数で行う） |
| 410 | GONE | - | リンクは存在するが、`expires_at <= now`（詳細仕様「有効期限ちょうどの時刻に開いた → 無効なリンクとして表示する」） |
| 500 | INTERNAL_ERROR | - | 保存済みの `timezone` を `time.LoadLocation` で解釈できなかった（発行時に検証済みのため通常は起きない。埋め込み `time/tzdata` の版が変わって削除された場合のみ）・DB 障害・レスポンスのマーシャリング失敗など内部エラー |

##### 処理順序（要点）

1. `RequireAuth` でセッションを解決する（未解決は 401）
2. アプリケーション層で現在時刻 `now` を1回取得し、以降のすべての判定に同じ値を使う
3. `sha256(token)` を計算し、`SELECT fbl.*, u.display_name FROM free_busy_links fbl JOIN users u ON u.id = fbl.user_id WHERE fbl.token_hash = ?` を実行する。行がなければ 404。`expires_at <= now` なら 410
4. `time.LoadLocation(link.timezone)` で `*time.Location` を取得する。失敗は 500
5. `start_date` から `end_date` までのローカル日付を1日ずつ走査し、`weekday_mask` に該当する日を抽出する。各日ごとに `start_minute`・`end_minute` の壁時計時刻を4の `Location` で解釈して UTC の `[dayStartUTC, dayEndUTC)` を求める（制約条件のサマータイムの扱いに従う）
   - `dayStartUTC == dayEndUTC`（開始・終了がどちらも切り替えの瞬間になる日）は展開から除く
   - 時間帯の開始のローカル日付が存在しない日は展開から除く（制約条件のとおり）
6. 5の結果が1件もなければ、7〜9を飛ばして10で `days: []` を返す。1件以上なら、最小 `dayStartUTC` と最大 `dayEndUTC` までの範囲と重なる発行者の予定を取得する（`event.sql` の `ListEventsWithTagsByUserAndDateRange` と同じ UNION 構成。`start_at`・`end_at` だけを読む）
7. 各日について、`now` の分未満を切り上げた `nowCeil` を使って可視範囲 `[max(dayStartUTC, nowCeil), dayEndUTC)` を求める。`nowCeil >= dayEndUTC` の日は結果に含めない
8. 可視範囲の中で、6で取得した予定と重なる区間を「埋まり」として切り出し、残りを「空き」とする。予定の端数は開始を分未満切り捨て・終了を分未満切り上げにそろえ、隣接・重複する埋まりを1つにまとめる
9. ローカル日付ごとにスロット配列をまとめ、`days[]` を `date` 昇順で組み立てる。スロットが 0 件になった日は含めない
10. 発行者の `display_name`・リンクの `timezone`・`start_minute`・`end_minute`・`days[]` を合わせて 200 を返す（0 件なら `days: []`）

#### API呼び出しシーケンス

##### 空き時間の共有画面の表示

```mermaid
sequenceDiagram
    actor User as ユーザー（発行者）
    participant UI as 画面（/free-busy-links）
    participant API as バックエンドAPI

    User->>UI: /free-busy-links を開く／再読み込み
    UI->>API: GET /free-busy-links
    alt 200 OK
        API-->>UI: 200 { links: [...] }
        UI-->>User: created_at の降順で各行を描画（0件なら「発行中の空き時間のリンクはありません。」）
    else 401
        API-->>UI: 401
        UI-->>User: ログイン画面へ遷移
    else 5xx・ネットワークエラー
        API-->>UI: 失敗
        UI-->>User: 「空き時間のリンクを取得できませんでした。」と「再読み込み」ボタン
    end
```

##### 空き時間のリンクの発行

```mermaid
sequenceDiagram
    actor User as ユーザー（発行者）
    participant UI as 画面（発行ダイアログ）
    participant API as バックエンドAPI

    User->>UI: 「リンクを発行」クリック
    UI-->>User: 発行ダイアログを表示（初期値: 来週月〜日 9:00〜18:00 など。有効期限は終了日の翌日0:00、ユーザーが編集するまで終了日の変更に追従）
    User->>UI: 入力して「発行」をクリック
    UI->>API: POST /free-busy-links（recipientNote?, startDate, endDate, weekdays, startMinute, endMinute, timezone, expiresAt）
    alt 201 Created
        API-->>UI: 201 { id, url: "/free-busy/{token}", ... }
        Note over UI: window.location.origin + url で完全URLを組み立てる
        UI-->>User: 「空き時間のリンクを発行しました」と完全URL・「コピー」ボタンを表示。「閉じる」で一覧の先頭に追加
    else 400 VALIDATION_ERROR
        API-->>UI: 400 { code: "VALIDATION_ERROR", details: [...] }
        UI-->>User: 入力欄に対応する details はその入力欄の下に表示し、それ以外（details なしを含む）はダイアログ内に共通メッセージを表示。入力値を保持
    else 401 / 5xx・ネットワークエラー
        API-->>UI: 失敗
        UI-->>User: 401 はログイン画面へ遷移、5xx はダイアログ内に「リンクを発行できませんでした。…」を表示し入力値を保持
    end
```

##### 空き時間のリンクの無効化

```mermaid
sequenceDiagram
    actor User as ユーザー（発行者）
    participant UI as 画面（無効化ダイアログ）
    participant API as バックエンドAPI

    User->>UI: 「無効にする」クリック
    UI-->>User: 「このリンクを無効にしますか？」ダイアログを表示
    User->>UI: 「無効にする」クリック
    UI->>API: DELETE /free-busy-links/{id}
    alt 204 または 404（別タブで先に無効化済み）
        API-->>UI: 204 または 404
        UI-->>User: ダイアログを閉じ、一覧から行を外し、トースト「リンクを無効にしました」を表示
    else 401
        API-->>UI: 401
        UI-->>User: ログイン画面へ遷移
    else 5xx・ネットワークエラー
        API-->>UI: 失敗
        UI-->>User: ダイアログ内に「リンクを無効にできませんでした。…」を表示
    end
```

##### 空き時間の閲覧

```mermaid
sequenceDiagram
    actor User as ユーザー（閲覧者、ログイン済）
    participant UI as 画面（/free-busy/{token}）
    participant API as バックエンドAPI

    User->>UI: /free-busy/{token} を開く／再読み込み
    UI->>API: GET /free-busy/{token}
    alt 200 OK
        API-->>UI: 200 { publisherDisplayName, timezone, startMinute, endMinute, days: [...] }
        UI-->>User: 「{publisherDisplayName}さんの空き時間」と日ごとの枠を表示（days が空なら「表示できる空き時間はありません。」。timezone を Intl.DateTimeFormat で解釈できないときは端末のタイムゾーンで表示し、その旨を見出しの下に表示）
    else 404 / 410
        API-->>UI: 404 または 410
        UI-->>User: 「このリンクは無効です」と本文を表示
    else 401
        API-->>UI: 401
        UI-->>User: /login?redirect=/free-busy/{token} へ遷移
    else 5xx・ネットワークエラー
        API-->>UI: 失敗
        UI-->>User: 「空き時間を取得できませんでした。」と「再読み込み」ボタン
    end
```

##### 未ログインでの閲覧

```mermaid
sequenceDiagram
    actor User as ユーザー（未ログイン）
    participant UI as SPA
    participant Login as ログイン画面（SPEC-001 / SPEC-012）
    participant API as バックエンドAPI

    User->>UI: /free-busy/{token} を開く
    UI->>API: GET /free-busy/{token}
    API-->>UI: 401 UNAUTHORIZED
    UI->>Login: /login?redirect=/free-busy/{token} へ遷移
    alt メールアドレス・パスワードでログイン成功
        Login->>API: POST /auth/login（SPEC-001）
        API-->>Login: 200 セッション発行
        Note over Login,API: 2要素認証が有効なら /login/two-factor?redirect=... を経てセッションを発行する（SPEC-016）
        Login->>UI: redirect の全体が ^/free-busy/[A-Za-z0-9_-]+$ に一致するためそのパスへ遷移
        UI->>API: GET /free-busy/{token}（上の「空き時間の閲覧」へ）
    else SSOでログイン
        Note over Login: sessionStorage に残っている遷移先のパスを削除し、redirect を保存して IdP へ遷移（SPEC-012）
        Note over Login: IdPから /sso/callback 画面に戻り、保存したパスを読み出して削除する
        alt IdPで認証した
            Login->>API: POST /auth/sso/{provider}/callback（SPEC-012）
            API-->>Login: 200 { status: "logged_in" } または { status: "registered" }
            Login->>UI: 保存した redirect のパスへ遷移
            UI->>API: GET /free-busy/{token}（上の「空き時間の閲覧」へ）
        else IdPでキャンセル（error=access_denied）・それ以外の error・コールバックAPIのエラー
            Login->>Login: /login?redirect=<保存したパス> へ遷移（SPEC-012 のとおり、エラーならメッセージを表示）
        end
    else アカウントを作成
        Login->>Login: /signup?redirect=/free-busy/{token} へ遷移
        Login->>API: POST /auth/signup（SPEC-001）
        API-->>Login: 201 セッション発行
        Login->>UI: redirect の全体が ^/free-busy/[A-Za-z0-9_-]+$ に一致するためそのパスへ遷移
        UI->>API: GET /free-busy/{token}（上の「空き時間の閲覧」へ）
    end
```
