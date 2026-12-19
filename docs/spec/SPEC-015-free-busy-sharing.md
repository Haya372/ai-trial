# 空き時間共有 仕様書

- 作成日: 2026-12-18
- 更新日: 2026-12-19
- ステータス: 承認済

## PRD参照

- PRD: PRD-015 空き時間共有（`docs/prd/PRD-015-free-busy-sharing.md`）
- Issue: #573

## 対象機能

ログイン中のユーザーが、期間・曜日・時間帯・有効期限を指定して空き時間のリンクを発行し、リンクを開いたログインユーザーに、指定範囲の中の自分の予定がある時間帯を「埋まり」、それ以外を「空き」として見せる機能。閲覧者には予定のタイトル・場所・メモ・URL・タグ・件数を返さない。発行者は発行済みのリンクを一覧で確認し、いつでも無効にできる。
振る舞いが関わる他の仕様書: [SPEC-001 ユーザー認証](./SPEC-001-auth.md)（ログイン・未ログイン時のアクセス）、[SPEC-002 カレンダー表示](./SPEC-002-calendar-view.md)（カレンダー画面のヘッダー・表示する予定）、[SPEC-004 予定共有](./SPEC-004-event-sharing.md)（共有から追加した予定・トークンの方式）、[SPEC-009 繰り返し予定](./SPEC-009-recurring-events.md)（繰り返しの各回）、[SPEC-012 SSOログイン](./SPEC-012-sso-login.md)（SSOでのログイン）、[SPEC-014 アカウント管理](./SPEC-014-account-management.md)（退会）。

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
5. 有効なリンクが1件もない場合は、一覧の位置に「発行中の空き時間のリンクはありません。」を表示する

#### 空き時間のリンクの発行

1. 「リンクを発行」ボタンをクリックすると、見出し「空き時間のリンクを発行」のダイアログを開く。ダイアログには以下の入力欄と、「予定の中身（タイトル・場所・メモなど）は相手に表示されません。予定がある時間帯だけが『埋まり』として表示されます。」という説明、「発行」ボタン、「キャンセル」ボタンを表示する
   - 「宛先メモ」: テキスト入力。初期値は空。自分だけが一覧で見る、誰に渡したリンクかのメモ
   - 「期間」: 開始日・終了日の日付入力。初期値は、今日を含む週の翌週の月曜日〜日曜日
   - 「曜日」: 月〜日の7つのチェックボックス。初期値は月〜金にチェック
   - 「時間帯」: 開始時刻・終了時刻の選択（0:00〜24:00を30分刻み）。初期値は9:00〜18:00
   - 「有効期限」: 日時入力。初期値は期間の終了日の翌日0:00
2. 「発行」をクリックすると、入力値を制約条件で確認したうえで、クライアントが期間・曜日・時間帯を発行者のタイムゾーンで展開し、各該当日のUTC時間帯の配列（各要素は発行者ローカル日付 `date` とUTCの `startAt` / `endAt`）と、期間のUTC範囲（期間の開始日0:00・期間の終了日の翌日0:00をUTCにした値）、有効期限（UTC）、表示用の値（宛先メモ・開始日・終了日・曜日・時間帯・タイムゾーン名）をサーバーに送って、空き時間のリンクを発行する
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
   - 各枠は「{H:mm}〜{H:mm}」と「空き」または「埋まり」を表示する。枠の終了が、その日（見出しの日付）の翌日の0:00に当たるときは「0:00」ではなく「24:00」と表示する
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
2. ログイン画面でメールアドレス・パスワードでログインに成功すると、カレンダー画面ではなく `redirect` のパスへ遷移し、空き時間を表示する
3. ログイン画面で「SSOでログイン」を選んだ場合は、IdPへ遷移する前に、`sessionStorage` に残っている遷移先のパスを削除してから、ログイン画面の `redirect`（下の4で従う値のときだけ）を保存する。`/sso/callback` 画面は、表示時に保存したパスを読み出して、サーバーの結果・`error` の有無にかかわらず削除する。SPEC-012 の `status = "logged_in"` でログインが完了したときだけ、読み出したパスがあればそのパスへ遷移する。パスがなければ SPEC-012 のとおりカレンダー画面（`/`）へ遷移する。それ以外の結果は SPEC-012 のとおりに遷移する
4. `redirect` に従うのは、`/free-busy/` で始まるパスだけとする。それ以外の値（外部URL・`//` で始まる値・ほかのパス）は無視し、SPEC-001・SPEC-012 のとおりカレンダー画面へ遷移する
5. ログイン画面の「アカウントを作成」リンクから登録した場合・SSOでアカウントを登録した場合（`status = "registered"`）は、`redirect` に従わず、SPEC-001・SPEC-012 のとおりカレンダー画面へ遷移する

#### 無効なリンクの閲覧

1. 無効にした（削除した）リンク・有効期限を過ぎたリンク・存在しないトークンのリンクを開くと、空き時間を表示せず、見出し「このリンクは無効です」と本文「リンクが無効にされたか、有効期限が過ぎています。発行した人に新しいリンクを依頼してください。」を表示する
2. 発行者が退会したリンクも、存在しないトークンとして同じ表示にする

#### 発行者の退会

1. 発行者が退会すると（SPEC-014 の「退会」）、その発行者の空き時間のリンクをアカウントと同じトランザクションで削除する

### 制約条件

- 空き時間のリンクの発行・一覧・無効化・閲覧は、ログイン中のユーザーだけが行える（PRDの非目標「未ログインの閲覧者への表示」）
- 一覧・無効化の対象はセッションのユーザーが発行したリンクだけとする。他のユーザーのリンクは、存在しないリンクと区別しない（PRDの非機能要件）
- 宛先メモは任意で、0〜50文字とする（前後の空白は除去してから判定する。除去後に空なら未入力として扱う）
- 期間の開始日・終了日は必須で、クライアントのローカル日付とする。開始日は発行時点のローカル日付（今日）以降、終了日は開始日以降とし、期間は開始日・終了日を含めて最大60日とする（閲覧時の判定対象の予定の件数を抑え、成功指標「95%以上が1秒以内」を満たすため）
- 曜日は1つ以上選ぶ
- 時間帯は1つの開始時刻・終了時刻で、選んだすべての曜日に共通とする。0:00〜24:00の30分刻みで、開始時刻は終了時刻より前とする
- 時間帯の時刻は、発行時の端末のタイムゾーンの壁時計時刻として扱う。クライアントが発行時に期間・曜日・時間帯を展開してUTC時間帯の配列（最大60件）に変換してからサーバーに送る（[ADR-036](../adr/ADR-036-api-datetime-utc.md) 決定3「ローカルの区切りはクライアントで計算してUTCで送る」の範囲内）。展開でローカル時刻に存在しない時刻（サマータイムの切り替えでとばされる時刻）に当たった場合は直後の存在する時刻として、重複する時刻（切り替えで2回現れる時刻）に当たった場合は早いほうの時刻として扱う。この扱いで開始と終了が同じ時刻になった時間帯（時間帯がとばされる時刻の中に収まる日）は、展開から除く
- サーバーは、展開した時間帯（`windows`）が表示用の値（期間・曜日・時間帯）を正しく展開したものかを検証しない（タイムゾーン名を解釈しないため）。展開はクライアントの責任とし、両者がずれた場合も閲覧時は保存した時間帯で判定する（PDM判断。展開の処理はクライアントのテストで担保する）
- サーバーはタイムゾーン名の意味を解釈しない（一覧・閲覧の表示用に保存するだけで、閲覧時の判定には使わない）。発行後にタイムゾーン規則が変わっても、保存済みのUTC時間帯でそのまま判定する
- 有効期限は必須で、発行時点より後、かつ期間の終了日の翌日0:00（リンクのタイムゾーン）以前とする。有効期限ちょうどの時刻は失効扱いとする（有効期限を含まない）。サーバー側は、期間のUTC終了が現在より後であること・有効期限が現在より後かつ期間のUTC終了以下であることで判定する
- タイムゾーンは、発行時の端末のタイムゾーンのIANA名（`Intl.DateTimeFormat().resolvedOptions().timeZone`）とし、1〜100文字の文字列として受け付ける（サーバーは内容を解釈しない）
- 発行後に期間・曜日・時間帯・有効期限・宛先メモは変更できない。変えたい場合は無効にして発行し直す
- トークンは推測困難なランダム値とし、DBにはハッシュだけを保存する（ADR-028 と同じ方式）。平文のトークンを含むURLは発行時のレスポンスで一度だけ返す
- 埋まりの判定には、発行者のカレンダー（SPEC-002 `GET /events`）に表示されるすべての予定を使う。自分で作成した予定（繰り返しの各回を含む）と、共有から追加した予定（SPEC-004）を含む
- 閲覧のレスポンスには、枠の開始日時・終了日時・空き/埋まりの区別、日付、発行者の表示名、タイムゾーンだけを含める。予定のID・タイトル・場所・メモ・URL・タグ・件数は含めない（PRDの非機能要件）
- 空き時間を返すのは、有効期限内で、発行者が存在するリンクだけとする（PRD成功指標「無効・期限切れのリンクで空き時間を返した件数0件」）
- 閲覧APIのレスポンスは、95%以上のリクエストで1秒以内に返す（PRD成功指標）。既存のHTTPメトリクス（`http_request_duration_seconds` / `http_slo_responses_total`。ADR-014・ADR-044）でエンドポイント単位に計測する。無効・期限切れのリンクへのリクエストはステータスコード別の件数で計測する

### エッジケース・境界値

#### 発行

- 宛先メモがちょうど50文字 → 発行できる
- 宛先メモが51文字以上 → 入力欄の下に「宛先メモは50文字以内で入力してください。」を表示し、発行しない。入力値は保持する
- 宛先メモが空白だけ → 未入力として発行する
- 開始日または終了日が空 → 空の入力欄の下に「期間を入力してください。」を表示し、発行しない
- 開始日が今日より前 → 開始日の入力欄の下に「開始日は今日以降の日付を指定してください。」を表示し、発行しない
- 開始日が今日 → 発行できる
- 終了日が開始日より前 → 終了日の入力欄の下に「終了日は開始日以降の日付を指定してください。」を表示し、発行しない
- 終了日が開始日と同じ → 発行できる（1日だけの期間）
- 期間がちょうど60日 → 発行できる
- 期間が61日以上 → 期間の入力欄の下に「期間は60日以内で指定してください。」を表示し、発行しない
- 曜日を1つも選ばない → 曜日の下に「曜日を1つ以上選んでください。」を表示し、発行しない
- 期間にサマータイムが始まる日を含み、時間帯がとばされる時刻の中に収まる（例: `America/New_York` の3月の切り替えの日に2:00〜3:00）→ その日は開始・終了がどちらも直後の存在する時刻（3:00）になり長さ0になるため、その日の時間帯は展開から除く。ほかの日の時間帯は発行する
- サマータイムで長さ0になる日を除くと、展開した時間帯が1件も残らない → 下の「期間の中に選んだ曜日の日が1日もない」と同じエラーを表示し、発行しない
- 期間の中に選んだ曜日の日が1日もない（例: 1日だけの期間で、その日の曜日を選んでいない）→ 曜日の下に「期間の中に、選んだ曜日の日がありません。」を表示し、発行しない（展開した時間帯が0件になり、空き時間を1つも表示できないリンクになるため）
- 展開したすべての時間帯の終了が発行時点以前（例: 15:00に、今日だけ・9:00〜10:00で発行）→ 時間帯の下に「期間と時間帯の中に、これから先の時間がありません。」を表示し、発行しない（開いても空き時間を表示できないリンクになるため）。終了が発行時点より後の時間帯が1件でもあれば発行できる
- 時間帯の開始時刻が終了時刻以降 → 時間帯の下に「終了時刻は開始時刻より後を指定してください。」を表示し、発行しない
- 時間帯が0:00〜24:00 → 発行できる（その日すべて）
- 期間にサマータイムが終わる日を含み、時間帯が0:00〜24:00 → 発行できる。その日の時間帯は、その日の長さ（例: 1時間ずれる地域では25時間）のUTC時間帯として展開する。時間帯の長さに上限は設けない
- 有効期限が空 → 「有効期限を入力してください。」を表示し、発行しない
- 有効期限が現在時刻以前 → 有効期限の下に「有効期限は現在より後の日時を指定してください。」を表示し、発行しない
- 有効期限が期間の終了日の翌日0:00より後 → 有効期限の下に「有効期限は期間の終了日の翌日0:00までの日時を指定してください。」を表示し、発行しない
- 有効期限がちょうど期間の終了日の翌日0:00 → 発行できる
- 入力欄のエラーは、該当する入力欄をすべて同時に表示する。入力値はすべて保持する
- 別のタブ・端末で発行してから、この画面で発行した → 発行自体は成功する。一覧には、再読み込みするまで別のタブ・端末で発行したリンクは表示されない
- 画面を開いたまま日付が変わってから発行した → クライアントが発行時点のローカル日付で開始日を判定し、今日より前ならエラーを表示する（開始日が今日以降かどうかの判定はクライアントで行う。サーバーは期間のUTC終了が現在より後であれば受け付け、過去分は閲覧時に自動で除外する）
- 端末のタイムゾーンを `Intl.DateTimeFormat().resolvedOptions().timeZone` で取得できなかった、またはクライアントが期間・曜日・時間帯のUTC展開に失敗した → ダイアログ内に「タイムゾーンを判別できなかったため、発行できませんでした。」を表示し、発行しない（サーバーへは送らない）
- 発行APIが400を返し、`details[].code` に入力欄に対応しないもの（`INVALID_WINDOWS`・`INVALID_TIMEZONE`・`INVALID_WEEKDAYS`、または `INVALID_PERIOD`・`INVALID_EXPIRES_AT` のうち画面の判定では通ったもの。端末の時計がずれている場合など）を含む → 入力欄に対応する `details` はその入力欄の下に表示し、それ以外はダイアログ内に「リンクを発行できませんでした。入力内容と端末の日時を確認して、再度お試しください。」を表示する。ダイアログは開いたまま入力値を保持する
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
- 発行後にリンクのタイムゾーンのサマータイム規則が変わった → 閲覧時はサーバーが保存済みのUTC時間帯でそのまま判定する（発行時にクライアントが展開した時刻を変更しない）。発行時のサマータイムの扱いは制約条件・「空き時間のリンクの発行」のエッジケースを参照
- 閲覧APIがサーバーエラー（5xx）・ネットワークエラーで失敗した → 「空き時間を取得できませんでした。」と「再読み込み」ボタンを表示する。「再読み込み」で取得し直す
- 閲覧APIが401を返した（ログイン中に別の端末でログアウトした場合を含む）→ ログイン画面（`/login?redirect=/free-busy/{token}`）へ遷移する
- トークンの形式が不正（空・長すぎる・使えない文字を含む）→ 存在しないトークンと同じく無効なリンクとして表示する

#### 未ログインでの閲覧

- ログイン画面の `redirect` が `/free-busy/` で始まらない（`https://example.com`・`//example.com`・`/settings/account` など）→ `redirect` を無視し、ログイン後はカレンダー画面へ遷移する
- ログイン後に開いたリンクが無効だった（ログイン中に有効期限を過ぎた・無効にされた）→ 無効なリンクとして表示する
- ログイン画面でログインに失敗した → SPEC-001・SPEC-011 のとおりエラーを表示し、`redirect` はURLに残したままにする
- SSOでIdPへ遷移した後、IdPでキャンセルした（`error=access_denied`）→ SPEC-012 のとおりログイン画面へ遷移する。保存した遷移先のパスは `/sso/callback` の表示時に削除済みのため、次のログインには使わない
- SSOでログインした結果が連携待ち（`status = "link_required"`）→ SPEC-012 のとおり連携画面へ遷移する。保存した遷移先のパスは `/sso/callback` の表示時に削除済みのため、連携後はカレンダー画面へ遷移する
- SSOのコールバックAPIがエラー（400・409・410・500など）を返した、またはIdPの画面から戻らずに離れた → コールバックのエラーは SPEC-012 のとおりに表示する。保存した遷移先のパスは、`/sso/callback` の表示時に削除するか、次に「SSOでログイン」を選んだときに削除するため、後の関係ないログインの遷移先にはならない
- すでにログイン中のユーザーがログイン画面を `redirect` 付きで開いた → ほかのログイン画面の表示と同じくログイン画面を表示し、ログインに成功したら `redirect` に従う

#### 他の仕様書の機能との組み合わせ

- 発行者が退会した後にリンクを開いた → 退会でリンクも削除されているため、無効なリンクとして表示する
- 閲覧者が退会したユーザーのセッションで開いた → セッションが無効なため401になり、ログイン画面へ遷移する
- 発行者が他のユーザーに共有した予定（SPEC-004）→ 発行者自身の予定として埋まりにする。その予定を追加した他のユーザーのリンクでも、そのユーザーの埋まりになる
- 閲覧者が発行者の予定を共有から追加していた → 閲覧者への表示は変わらない（発行者の予定の中身は表示しない）

## 設計

### ドメインモデル

- `FreeBusyLink`（エンティティ・集約ルート）— 空き時間のリンク1件を表す。`Event` 集約とは別集約で、発行者ID・トークンハッシュ・表示用の値（宛先メモ・期間の開始日・終了日・曜日・時間帯・タイムゾーン名）・期間のUTC終了・有効期限・発行日時を持つ。用語・ビジネスルールは [FreeBusyLink ドメイン](../domain/freebusylink.md) を参照
- `FreeBusyLinkWindow`（エンティティ）— `FreeBusyLink` 集約に属する、閲覧時の埋まり判定に使うUTC時間帯1件。発行時にクライアントが期間・曜日・時間帯から展開した値（発行者ローカル日付 `date`・UTC の `startAt`・`endAt`）を保存する。1件の `FreeBusyLink` に 1〜60 件（最大60日 × 1窓/日）
- トークンの生成・保存方式（32バイト `crypto/rand` + base64url / DBはSHA-256ハッシュのみ）: [ADR-028](../adr/ADR-028-event-share-token.md) と同じ方式を使う
- 期間・曜日・時間帯のUTC展開はクライアントが発行時に行い、サーバーはタイムゾーン名を解釈しない（[ADR-036](../adr/ADR-036-api-datetime-utc.md) 決定3「ローカルの区切りはクライアントで計算してUTCで送る」の範囲内）。発行後にタイムゾーン規則が変わっても、保存済みのUTC時間帯でそのまま判定する
- 埋まり判定に使う予定: 発行者のカレンダー（[SPEC-002](./SPEC-002-calendar-view.md) `GET /events`）に出る予定、すなわち発行者自身の予定（繰り返しの各回を含む）と、共有から追加した予定（[SPEC-004](./SPEC-004-event-sharing.md)）を対象とする。既存 `apps/backend/db/queries/event.sql` の `ListEventsWithTagsByUserAndDateRange` と同じ UNION 構成で取得し、タイトル・メモ・場所・URL・タグ・シリーズ情報は読み出さず、`start_at`・`end_at` だけを使う（PRDの非機能要件）

### DB設計

| テーブル | カラム | 型 | 制約 | 備考 |
|---|---|---|---|---|
| free_busy_links | id | UUID | PRIMARY KEY, DEFAULT `uuid_generate_v4()` | リンクID。`DELETE /free-busy-links/{id}` のパスパラメータに使う |
| free_busy_links | user_id | UUID | NOT NULL, REFERENCES `users(id)` ON DELETE CASCADE | 発行者。退会でリンクも削除（[SPEC-014](./SPEC-014-account-management.md) 退会） |
| free_busy_links | token_hash | TEXT | NOT NULL, UNIQUE | 平文トークンの SHA-256（[ADR-028](../adr/ADR-028-event-share-token.md) と同じパターン）。平文トークンは保存しない |
| free_busy_links | recipient_note | VARCHAR(50) | NOT NULL, DEFAULT `''` | 宛先メモ。前後の空白を除去した値。未入力は空文字列。表示用（閲覧時の埋まり判定には使わない） |
| free_busy_links | start_date | DATE | NOT NULL | 期間の開始日（発行者のタイムゾーンのローカル日付）。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| free_busy_links | end_date | DATE | NOT NULL | 期間の終了日（同上）。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| free_busy_links | weekday_mask | SMALLINT | NOT NULL | 選択した曜日のビットマスク。`bit 0 = 月`〜`bit 6 = 日`。1件以上選択する制約条件を満たすため1〜127。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| free_busy_links | start_minute | SMALLINT | NOT NULL | 時間帯の開始（0:00 を基準にした分）。0〜1410、30 の倍数。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| free_busy_links | end_minute | SMALLINT | NOT NULL | 時間帯の終了（分）。30〜1440、30 の倍数。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| free_busy_links | timezone | TEXT | NOT NULL | 発行時の端末のIANAタイムゾーン名。1〜100文字。サーバーは意味を解釈せず、一覧・閲覧の表示にそのまま返す（[ADR-019](../adr/ADR-019-enum-management.md) の方針に合わせDBには値域の制約を置かない） |
| free_busy_links | period_end_at | TIMESTAMPTZ | NOT NULL | 期間の終了日の翌日 0:00（発行者のタイムゾーン）をUTCに変換した値。発行時にクライアントが計算して送る。有効期限の上限判定、全期間が過去になったかの判定に使う |
| free_busy_links | expires_at | TIMESTAMPTZ | NOT NULL | 有効期限（UTC、[ADR-036](../adr/ADR-036-api-datetime-utc.md)）。`expires_at` ちょうどの時刻は失効扱い |
| free_busy_links | created_at | TIMESTAMPTZ | NOT NULL, DEFAULT `NOW()` | 発行日時 |
| free_busy_links | （チェック制約） | - | CHECK (`end_date >= start_date AND end_date - start_date <= 59`) | 期間は1日以上60日以下（開始日・終了日を含む） |
| free_busy_links | （チェック制約） | - | CHECK (`weekday_mask BETWEEN 1 AND 127`) | 曜日を1つ以上選ぶ |
| free_busy_links | （チェック制約） | - | CHECK (`start_minute >= 0 AND end_minute <= 1440 AND start_minute < end_minute AND start_minute % 30 = 0 AND end_minute % 30 = 0`) | 時間帯は 0:00〜24:00 の 30 分刻みで、開始 < 終了 |
| free_busy_links | （チェック制約） | - | CHECK (`expires_at <= period_end_at`) | 有効期限は期間のUTC終了以下 |
| free_busy_links | （チェック制約） | - | CHECK (`date_trunc('minute', period_end_at) = period_end_at`) | 期間のUTC終了は分単位 |
| free_busy_links | （チェック制約） | - | CHECK (`char_length(timezone) BETWEEN 1 AND 100`) | タイムゾーン名の長さ |
| free_busy_links | （インデックス） | - | `idx_free_busy_links_user_id_created_at` on (`user_id`, `created_at` DESC) | 発行者単位の一覧（有効期限内を `WHERE expires_at > NOW()` で絞ったうえで `created_at` 降順）に使う |
| free_busy_link_windows | id | UUID | PRIMARY KEY, DEFAULT `uuid_generate_v4()` | 時間帯ID |
| free_busy_link_windows | free_busy_link_id | UUID | NOT NULL, REFERENCES `free_busy_links(id)` ON DELETE CASCADE | 所属するリンク。リンク削除で CASCADE 削除 |
| free_busy_link_windows | date | DATE | NOT NULL | 発行者のタイムゾーンのローカル日付。閲覧レスポンスの `days[].date` にそのまま返す |
| free_busy_link_windows | start_at | TIMESTAMPTZ | NOT NULL | 時間帯の開始（UTC） |
| free_busy_link_windows | end_at | TIMESTAMPTZ | NOT NULL | 時間帯の終了（UTC） |
| free_busy_link_windows | （チェック制約） | - | CHECK (`start_at < end_at`) | 開始 < 終了 |
| free_busy_link_windows | （チェック制約） | - | CHECK (`date_trunc('minute', start_at) = start_at AND date_trunc('minute', end_at) = end_at`) | 分単位（秒・小数秒が0） |
| free_busy_link_windows | （インデックス） | - | `idx_free_busy_link_windows_link_id_start_at` on (`free_busy_link_id`, `start_at`) | リンク単位の時間帯取得（`ORDER BY start_at` で `days` の昇順を得る）と、CASCADE 削除時のインデックスに使う |

- 無効化は `DELETE FROM free_busy_links WHERE id = ? AND user_id = ?` による物理削除とし、論理削除フラグは持たない（無効化は元に戻せないため。基本フロー「空き時間のリンクの無効化」）。子テーブルは CASCADE で同時に削除される
- 時間帯どうしが重ならないことは、DBの制約ではなくアプリケーション層で `windows[]` を並べて検証する（行をまたぐ条件のため）
- 期限切れの `free_busy_links` の削除バッチは本仕様ではスコープ外とし、別Issueで扱う（レコードは有効期限で自然に無効化されるため、当面は蓄積量が運用上問題になる規模にはならない）
- Command系（発行・無効化）は [ADR-022](../adr/ADR-022-cqrs.md) の論理CQRS方針に沿って Query系（一覧・閲覧）と分離する。書き込みは [ADR-024](../adr/ADR-024-transaction-management.md)・[ADR-047](../adr/ADR-047-repository-writes-require-transaction.md) の方針どおり `TransactionManager.RunInTx` の中で親行の INSERT と子行の一括 INSERT を同一トランザクションで行う
- `weekday_mask` のビットは、ドメイン層の `Weekday` 値オブジェクトで月（`bit 0`）〜日（`bit 6`）にマッピングする。API の `weekdays` は1（月）〜7（日）の整数配列で表し、ドメインと DB の境界で変換する

### API設計

エラーレスポンスの共通構造（`code` / `message` / `details`）は [ADR-013](../adr/ADR-013-api-error-structure.md) を参照。日時の形式とタイムゾーンの扱いは [ADR-036](../adr/ADR-036-api-datetime-utc.md) を参照。

| メソッド | パス | 認証 | リクエスト | レスポンス | エラー（HTTPステータス） |
|---|---|---|---|---|---|
| POST | /free-busy-links | セッションCookie（必須） | 表示用の値（`recipientNote?` / `startDate` / `endDate` / `weekdays` / `startMinute` / `endMinute` / `timezone`）、判定用の値（`windows[]`（各要素 `date` / `startAt` / `endAt`）/ `periodStartAt` / `periodEndAt` / `expiresAt`） | 201 `FreeBusyLinkWithToken` | 400 `VALIDATION_ERROR` / 401 `UNAUTHORIZED` / 500 `INTERNAL_ERROR` |
| GET | /free-busy-links | セッションCookie（必須） | なし | 200 `{ links: FreeBusyLinkSummary[] }` | 401 `UNAUTHORIZED` / 500 `INTERNAL_ERROR` |
| DELETE | /free-busy-links/{id} | セッションCookie（必須） | なし | 204 | 400 `VALIDATION_ERROR` / 401 `UNAUTHORIZED` / 404 `NOT_FOUND` / 500 `INTERNAL_ERROR` |
| GET | /free-busy/{token} | セッションCookie（必須。`RequireAuth`） | なし | 200 `FreeBusyAvailability` | 401 `UNAUTHORIZED` / 404 `NOT_FOUND` / 410 `GONE` / 500 `INTERNAL_ERROR` |

発行者用のエンドポイントは `/free-busy-links`、閲覧用のエンドポイントは `/free-busy/{token}` に分ける（SPEC-004 の `/events/{id}/shares`（発行者）と `/shares/{token}`（閲覧者）を分けるスタイルに合わせる）。画面からは他のAPIと同じく `/api` の接頭辞を付けて呼ぶ（`/api/free-busy/{token}`）ため、SPAの閲覧ルート `/free-busy/{token}` とは衝突しない

#### POST /free-busy-links

発行ダイアログの「発行」ボタンから送る。クライアントが期間・曜日・時間帯を発行者のタイムゾーンでUTC時間帯の配列に展開してから送り、サーバーは展開済みの値を保存するだけでタイムゾーン名を解釈しない（[ADR-036](../adr/ADR-036-api-datetime-utc.md) 決定3）。

##### リクエスト

| 場所 | フィールド | 型 | 必須 | 制約 | 説明 |
|---|---|---|---|---|---|
| cookie | session_id | string | 必須 | 平文のセッショントークン | `RequireAuth` ミドルウェアが検証する |
| body | recipientNote | string | 任意 | 前後の空白を除去したうえで 0〜50 文字 | 宛先メモ。省略・空・空白のみは空文字列として保存する |
| body | startDate | string(date) | 必須 | `YYYY-MM-DD` | 期間の開始日（発行者のタイムゾーンのローカル日付）。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない）。「今日以降か」の判定はクライアントだけが行う |
| body | endDate | string(date) | 必須 | `YYYY-MM-DD`。`startDate` 以降、かつ `startDate` と `endDate` を含めて最大 60 日 | 期間の終了日。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| body | weekdays | integer[] | 必須 | 1〜7（1 = 月〜7 = 日）の整数の配列、1 件以上、重複なし | 対象とする曜日。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| body | startMinute | integer | 必須 | 0〜1410、30 の倍数、`endMinute` より小さい | 時間帯の開始（0:00 を基準にした分）。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| body | endMinute | integer | 必須 | 30〜1440、30 の倍数、`startMinute` より大きい | 時間帯の終了（0:00 を基準にした分）。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| body | timezone | string | 必須 | 1〜100 文字の非空文字列（サーバーは意味を解釈しない） | 発行時の端末のIANAタイムゾーン名。一覧・閲覧の表示にそのまま使う |
| body | windows | array | 必須 | 1〜60 件、`date` 昇順・重複なし、各要素は以下の制約を満たす | クライアントが期間 × 曜日を展開した各該当日のUTC時間帯 |
| body | windows[].date | string(date) | 必須 | `YYYY-MM-DD`。発行者のタイムゾーンのローカル日付。`startDate` 以上 `endDate` 以下 | その窓の発行者ローカル日付。閲覧レスポンスにそのまま返す |
| body | windows[].startAt | string(date-time) | 必須 | RFC 3339、末尾 `Z`。分単位（秒・小数秒が0）。`periodStartAt` 以上 `periodEndAt` 以下、同じ配列要素の `endAt` より小さい | 窓の開始（UTC） |
| body | windows[].endAt | string(date-time) | 必須 | RFC 3339、末尾 `Z`。分単位（秒・小数秒が0）。`periodStartAt` 以上 `periodEndAt` 以下、`startAt` より大きく、次の要素の `startAt` 以下（時間帯どうしが重ならない。1件の長さに上限は設けない） | 窓の終了（UTC） |
| body | periodStartAt | string(date-time) | 必須 | RFC 3339、末尾 `Z`。分単位（秒・小数秒が0）。`periodEndAt` より小さい | 期間の開始日 0:00（発行者のタイムゾーン）をUTCに変換した値 |
| body | periodEndAt | string(date-time) | 必須 | RFC 3339、末尾 `Z`。分単位（秒・小数秒が0）。発行時点より後 | 期間の終了日の翌日 0:00（発行者のタイムゾーン）をUTCに変換した値。有効期限の上限判定・保存に使う |
| body | expiresAt | string(date-time) | 必須 | RFC 3339、末尾 `Z`（[ADR-036](../adr/ADR-036-api-datetime-utc.md)）。発行時点より後、かつ `periodEndAt` 以下 | 有効期限（UTC） |

- 「開始日が今日以降か」のようにローカル日付が必要な判定はクライアントで行う（サーバーはタイムゾーン名を解釈せず、ローカル日付を再計算しない）。サーバーは上記のUTC値だけを検証する
- 展開でサマータイムによりローカル時刻に存在しない時刻に当たった場合は直後の存在する時刻として、重複する時刻に当たった場合は早いほうの時刻として、クライアントが扱う（制約条件を参照）。この扱いで開始と終了が同じ時刻になった時間帯は、クライアントが展開から除いて送らない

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
| 400 | VALIDATION_ERROR | - | リクエストボディが JSON としてデコードできない、または必須フィールドが欠落している、または日時フィールドが RFC 3339・末尾 `Z` でない |
| 400 | VALIDATION_ERROR | NOTE_TOO_LONG | `recipientNote` が前後の空白を除去した後に 50 文字を超える |
| 400 | VALIDATION_ERROR | INVALID_PERIOD | `endDate` が `startDate` より前、期間が 60 日を超える、`periodStartAt >= periodEndAt`、または `periodEndAt` が現在時刻以前（期間が全部過去）、または `periodStartAt`・`periodEndAt` が分単位でない |
| 400 | VALIDATION_ERROR | INVALID_TIMEZONE | `timezone` が空、または 100 文字を超える（長さ・空の形式チェックのみ） |
| 400 | VALIDATION_ERROR | NO_WEEKDAY_SELECTED | `weekdays` が空 |
| 400 | VALIDATION_ERROR | INVALID_WEEKDAYS | `weekdays` が 1〜7 以外の値・重複を含む（画面の操作では起きないため、入力欄に対応しないエラーとして扱う） |
| 400 | VALIDATION_ERROR | INVALID_TIME_WINDOW | `startMinute`・`endMinute` が 0〜1440 の 30 分刻みでない、または `startMinute >= endMinute` |
| 400 | VALIDATION_ERROR | INVALID_WINDOWS | `windows` が空・61 件以上、`date` が `startDate`〜`endDate` の範囲外、`date` が昇順でない・重複、要素の `startAt >= endAt`、要素が前の要素と重なる（`startAt` が前の要素の `endAt` より前）、または `startAt`・`endAt` が `periodStartAt`〜`periodEndAt` の範囲外、または要素の `startAt`・`endAt` が分単位でない、またはすべての要素の `endAt` が現在時刻以前 |
| 400 | VALIDATION_ERROR | INVALID_EXPIRES_AT | `expiresAt` が現在時刻以前、または `expiresAt > periodEndAt` |
| 401 | UNAUTHORIZED | - | `RequireAuth` がセッションを解決できない |
| 500 | INTERNAL_ERROR | - | 想定外のサーバーエラー |

- 400 系の各種エラーは、該当するすべての `details[]` を同じレスポンスで返す（詳細仕様「入力欄のエラーは、該当する入力欄をすべて同時に表示する」）

##### 処理順序（要点）

1. Cookie `session_id` から現在のセッションとユーザーを解決する（未解決は 401 `UNAUTHORIZED`）
2. リクエストボディを受け取り、形式と範囲を検証する（検出可能な `details` をまとめて 400 で返す）
3. `token = base64url(crypto/rand.Read(32))`、`tokenHash = sha256(token)` を生成する
4. `TransactionManager.RunInTx`（[ADR-024](../adr/ADR-024-transaction-management.md)・[ADR-047](../adr/ADR-047-repository-writes-require-transaction.md)）の中で以下を実行する
    - `INSERT INTO free_busy_links (..., period_end_at, expires_at, ...)`（親行）
    - `INSERT INTO free_busy_link_windows (free_busy_link_id, date, start_at, end_at) VALUES (...)`（`windows[]` を1回の一括 INSERT で挿入）
5. COMMIT して 201 を返す。平文の `token` は4で挿入した行と同時にレスポンスでのみ返す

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
- 有効期限を過ぎたリンクは返さない（`WHERE expires_at > NOW()`。詳細仕様「有効期限を過ぎていないリンクだけを、発行日時の新しい順に表示する」）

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

SPA の空き時間表示画面（`/free-busy/{token}`）が、表示時・再読み込み時に呼ぶ。発行時にクライアントが展開して保存したUTC時間帯と、発行者の予定を突き合わせて返す。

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
| days | array | 否（0 件のときは空配列） | 日ごとの枠の一覧。`days[].date` の昇順 |
| days[].date | string(date) | 否 | 発行者のタイムゾーンのローカル日付（`YYYY-MM-DD`）。保存済み `free_busy_link_windows.date` をそのまま返す。少なくとも1つの枠が閲覧時点より後に終わる日だけを含める |
| days[].slots | array | 否（1 件以上） | その日の時間帯を区切った枠。`slots[].startAt` の昇順。隣接・重複する「埋まり」は1つの枠にまとめる |
| days[].slots[].startAt | string(date-time) | 否 | 枠の開始（UTC）。閲覧時点をまたぐ枠は開始を閲覧時点（分未満を切り上げ）に置き換える |
| days[].slots[].endAt | string(date-time) | 否 | 枠の終了（UTC）。`startAt < endAt` |
| days[].slots[].status | string | 否 | `"free"` または `"busy"`（[ADR-019](../adr/ADR-019-enum-management.md) の方針でアプリケーション層の定数で管理） |

- 予定の ID・タイトル・場所・メモ・URL・タグ・件数はレスポンスに含めない（PRD の非機能要件・制約条件）
- 空き時間は、リクエストを受けた時点の予定から判定する。発行後に追加・変更・削除した予定も反映する
- 閲覧時点より前の枠は返さない。閲覧時点をまたぐ枠は `startAt` を閲覧時点（分未満を切り上げ）に置き換える。切り上げで `startAt == endAt` となる枠は返さない。枠が 0 件になった日は `days` に含めない
- 予定の秒を含む日時は、埋まりの枠の開始を分未満切り捨て、終了を分未満切り上げにそろえてから「隣接・重複する埋まりの合算」を行う（詳細仕様エッジケース「予定の開始日時・終了日時が分単位でない」「予定の時間の間隔が1分未満で隣接しない」）
- サーバーはタイムゾーン名を解釈しない。日ごとの区切りと時間帯は、発行時に保存した `free_busy_link_windows` の UTC 値をそのまま使う（発行後にタイムゾーン規則が変わっても判定結果は変わらない）

##### エラー

| HTTPステータス | code | details[].code | 発生条件 |
|---|---|---|---|
| 401 | UNAUTHORIZED | - | `RequireAuth` がセッションを解決できない（未ログイン・セッション無効）。フロントは `/login?redirect=/free-busy/{token}` へ遷移する |
| 404 | NOT_FOUND | - | `sha256(token)` に一致するリンクが存在しない（未発行・無効化で削除済み・トークンの形式不正）、または発行者が存在しない（退会で CASCADE 削除済み。通常は起きないがレアケース）。4つのケースを区別せず同一の `message` を返す（計測はステータスコード別の件数で行う） |
| 410 | GONE | - | リンクは存在するが、`expires_at <= NOW()`（詳細仕様「有効期限ちょうどの時刻に開いた → 無効なリンクとして表示する」） |
| 500 | INTERNAL_ERROR | - | DB 障害・レスポンスのマーシャリング失敗など内部エラー |

##### 処理順序（要点）

1. `RequireAuth` でセッションを解決する（未解決は 401）
2. `sha256(token)` を計算し、`SELECT fbl.user_id, fbl.timezone, fbl.expires_at, u.display_name FROM free_busy_links fbl JOIN users u ON u.id = fbl.user_id WHERE fbl.token_hash = ?` を実行する。行がなければ 404。`expires_at <= NOW()` なら 410
3. 保存済みの時間帯を `SELECT date, start_at, end_at FROM free_busy_link_windows WHERE free_busy_link_id = ? AND end_at > NOW() ORDER BY start_at` で取得する（終了が閲覧時点以前の窓はこの時点で除外する）
4. 3が0件（有効期限内だが、すべての時間帯が閲覧時点以前に終わっている）なら、5〜6を飛ばして7で `days: []` を返す。1件以上なら、3の最小 `start_at` から最大 `end_at` までの範囲と重なる発行者の予定を取得する（`event.sql` の `ListEventsWithTagsByUserAndDateRange` と同じ UNION 構成。`start_at`・`end_at` だけを読む）
5. 各窓について、閲覧時点 `now` の分未満を切り上げた `nowCeil` を使って `[max(window.start_at, nowCeil), window.end_at)` を可視範囲とし、その中で予定と重なる区間を「埋まり」として切り出し、残りを「空き」とする。予定の端数は開始を分未満切り捨て・終了を分未満切り上げにそろえ、隣接・重複する埋まりを1つにまとめる
6. `window.date` ごとにスロット配列をまとめ、`days[]` を `date` 昇順で組み立てる。スロットが 0 件になった日は含めない
7. 発行者の `display_name`・リンクの `timezone`・`days[]` を合わせて 200 を返す（0 件なら `days: []`）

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
    UI-->>User: 発行ダイアログを表示（初期値: 来週月〜日 9:00〜18:00 など）
    User->>UI: 入力して「発行」をクリック
    Note over UI: 期間 × 曜日を発行者のタイムゾーンで展開し、windows[], periodStartAt, periodEndAt, expiresAt を UTC で組み立てる
    UI->>API: POST /free-busy-links（表示用の値 + windows[] + periodStartAt + periodEndAt + expiresAt）
    alt 201 Created
        API-->>UI: 201 { id, url: "/free-busy/{token}", ... }
        Note over UI: window.location.origin + url で完全URLを組み立てる
        UI-->>User: 「空き時間のリンクを発行しました」と完全URL・「コピー」ボタンを表示。「閉じる」で一覧の先頭に追加
    else 400 VALIDATION_ERROR
        API-->>UI: 400 { code: "VALIDATION_ERROR", details: [...] }
        UI-->>User: 該当する入力欄の下にエラー文言を表示し、入力欄に対応しない details はダイアログ内に共通メッセージを表示。入力値を保持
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
        API-->>UI: 200 { publisherDisplayName, timezone, days: [...] }
        UI-->>User: 「{publisherDisplayName}さんの空き時間」と日ごとの枠を表示（days が空なら「表示できる空き時間はありません。」）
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
        Login->>UI: redirect が /free-busy/ で始まるためそのパスへ遷移
        UI->>API: GET /free-busy/{token}（上の「空き時間の閲覧」へ）
    else SSOでログイン
        Note over Login: sessionStorage に残っている遷移先のパスを削除し、redirect を保存して IdP へ遷移（SPEC-012）
        Note over Login: IdPから /sso/callback 画面に戻り、保存したパスを読み出して削除する
        Login->>API: POST /auth/sso/{provider}/callback（SPEC-012）
        API-->>Login: 200 { status: "logged_in" }
        Login->>UI: 保存した redirect のパスへ遷移
        UI->>API: GET /free-busy/{token}（上の「空き時間の閲覧」へ）
    end
```
