# FreeBusyLink ドメイン

## 概要

発行者のカレンダーの空き時間を、期間・曜日・時間帯で区切ってリンクで共有するためのドメイン。リンクを開いたログインユーザーには、指定範囲内に発行者の予定がある時間帯を「埋まり」、それ以外を「空き」として表示する。予定のタイトル・場所・メモ・URL・タグ・件数はドメインの外に出さない。

リンクには IANA タイムゾーン名を保存し、閲覧時にサーバーが期間・曜日・時間帯を UTC 区間に展開して予定と突き合わせる（[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md)）。[ADR-037](../adr/ADR-037-recurrence-timezone-calculation.md) 決定5 と同じく `time.LoadLocation` + 埋め込み `time/tzdata` を使う。サマータイムの切り替えで一意に決まらないローカル時刻は、存在しない時刻を切り替えの瞬間に寄せ（繰り返し予定（[SPEC-009](../spec/SPEC-009-recurring-events.md)）とは異なる）、重複する時刻を1回目とし、存在しない日を除く（下のビジネスルールを参照）。

## 用語定義

| 用語 | 説明 |
|---|---|
| FreeBusyLink | 空き時間のリンク1件を表す集約ルート。発行者ID・トークンハッシュ・宛先メモ・期間（開始日・終了日）・曜日・時間帯（開始分・終了分）・タイムゾーン・有効期限・発行日時を持つ |
| トークン (token) | 閲覧URL（`/free-busy/{token}`）に含まれる平文の値。発行時に一度だけ払い出し、DBには保存しない |
| トークンハッシュ (token_hash) | トークンのSHA-256ハッシュ値。DBにはこの値だけを保存し、閲覧時はリクエストされたトークンをハッシュ化して照合する（[ADR-028](../adr/ADR-028-event-share-token.md)） |
| 期間 (StartDate / EndDate) | リンクが対象とする日付の範囲。どちらも `Timezone` のローカル日付 |
| 曜日 (Weekdays) | 期間の中で対象とする曜日の集合。月〜日から1つ以上を選ぶ |
| 時間帯 (StartMinute / EndMinute) | 1日の中で対象とする時刻の範囲。0:00 を基準にした分で表し、30 分刻みで `StartMinute < EndMinute`。`Timezone` の壁時計時刻として扱う |
| タイムゾーン (Timezone) | 発行時の端末のIANAタイムゾーン名（例: `Asia/Tokyo`）を表す値オブジェクト。`time.LoadLocation` で解釈できる1〜100文字の文字列で、`"Local"` ではない。期間・曜日・時間帯の解釈と、閲覧時の表示に使う |
| 宛先メモ (RecipientNote) | 発行者だけが一覧で見る、誰に渡したかのメモ。前後の空白を除去したうえで、Unicode のコードポイント数で 0〜50 文字 |
| 有効期限 (ExpiresAt) | リンクが閲覧できる期限。`ExpiresAt` ちょうどの時刻は失効扱いとする |

## ビジネスルール

### トークン・基本属性

- トークンは `crypto/rand` による 32 バイトのランダム値を base64url（パディングなし）でエンコードして生成する（[ADR-028](../adr/ADR-028-event-share-token.md) と同じ方式）
- 平文トークンは DB に保存しない。DB にはトークンの SHA-256 ハッシュ値だけを保存する
- `RecipientNote` は前後の空白を除去した値を保存し、除去後に空なら未入力（空文字列）として扱う。長さは Unicode のコードポイント数で数える（画面・サーバー・DB で同じ単位）

### 期間・曜日・時間帯

- `StartDate` は発行時点の `Timezone` のローカル日付（今日）以降、`EndDate` は `StartDate` 以降で、`StartDate` と `EndDate` を含めて最大 60 日とする
- `Weekdays` は月〜日の7つから1つ以上を含む
- `StartMinute`・`EndMinute` はともに 0〜1440 の 30 分刻み（30 の倍数）で、`StartMinute < EndMinute` を満たす

### タイムゾーンとUTC展開

- `Timezone` は `time.LoadLocation` で解釈できる IANA タイムゾーン名でなければならない。空文字列と `"Local"` は解釈できても受け付けない（`time.LoadLocation` は `""` を UTC、`"Local"` をサーバーのタイムゾーンとして解釈し、エラーにしないため。繰り返し予定の `NewSeriesTimezone` と同じ）。バックエンドのバイナリは `time/tzdata` を埋め込んで実行環境のタイムゾーンデータベースに依存しない（[ADR-037](../adr/ADR-037-recurrence-timezone-calculation.md) 決定5、[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md)）
- 期間・曜日・時間帯のUTC展開はサーバーが発行時（検証）・閲覧時（埋まり判定）に行う。保存するのは入力値（期間・曜日・時間帯・`Timezone`）だけで、展開結果はキャッシュしない
- サマータイムの切り替えで、ローカル時刻→UTCへの変換が一意に決まらない場合は、次のとおり扱う（[ADR-050](../adr/ADR-050-free-busy-timezone-calculation.md)）。Go の `time.Date` はこれらの時刻をゾーンごとに異なる向きに解決するため、そのまま使わない
  - ローカル時刻に存在しない時刻（サマータイムの切り替えでとばされる時刻）に当たった場合は、切り替えの瞬間（とばされた時刻の直後の、存在する最初の時刻）として扱う（例: `America/New_York` の 2027-03-14 の 2:30 は 3:00 EDT（07:00Z）、`America/Santiago` の 2027-09-05 の 0:00 は 1:00（04:00Z））。時間帯は「見せる範囲」なので、切り替え後に実在する時間を範囲から落とさないため。繰り返し予定（[SPEC-009](../spec/SPEC-009-recurring-events.md)）の「切り替え前のオフセットで解釈する」とは異なる
  - ローカル時刻に2回現れる時刻（切り替えで重複する時刻）に当たった場合は、1回目（切り替え前のオフセット）として扱う
  - ローカル日付が存在しない日（日付変更線の移動などで飛ばされた日）は、その日の時間帯を展開から除く
- 上の扱いを、日ごとの時間帯の開始・終了の「ローカル時刻→UTCの変換」に当てる。期間の終了日の翌日 0:00（有効期限の上限）のように1つの時点を求める変換と、24:00 に終わる時間帯（`endMinute = 1440`）の終了（翌日の 0:00）の変換には、存在しない時刻・重複する時刻の扱いだけを当てる。その日付自体が存在しない場合（`Pacific/Apia` の 2011-12-30 など）は、次に存在する日の 0:00 とする。「ローカル日付が存在しない日は除く」は時間帯の日（開始の日付）だけで判定し、翌日が存在しないことでその日の時間帯を除かない
- 変換の結果、ある日の時間帯の開始と終了が同じ時刻になった場合（時間帯の開始・終了がどちらも、とばされる時刻の中か切り替えの瞬間に当たる日。例: `America/New_York` の 2027-03-14 の 2:00〜3:00）は、その日の時間帯を展開から除く
- 時間帯1件の長さに固定の上限は設けない（サマータイムの切り替えの日は1日の長さが地域ごとに変わり、0:00〜24:00 の時間帯は 23 時間・25 時間などになるため）
- 発行後に `Timezone` のサマータイム規則が変わっても、サーバーは閲覧時に新しい規則で展開し直す（保存するのは入力値のみで、UTC展開結果は保存しないため）

### 有効期限と発行可否

- `ExpiresAt` は発行時点より後、かつ期間の終了日の翌日 0:00（`Timezone`）以前とする。`ExpiresAt` ちょうどの時刻は失効扱い（有効期限を含まない）
- 発行時に、期間・曜日・時間帯を展開した結果、「終了が発行時点を分単位に切り上げた時刻より後」かつ「開始が `ExpiresAt` より前」の時間帯が1件以上なければ発行を拒否する（開いても1件も空き時間を表示できないリンクは作らせないため）
- 有効なリンクの件数に上限は設けない

### 変更・削除

- 発行後に `RecipientNote`・期間・`Weekdays`・時間帯・`Timezone`・`ExpiresAt` は変更できない。変えたい場合は無効化して発行し直す
- 発行者が削除されたら、その `FreeBusyLink` も合わせて削除される。この削除はインフラ層の外部キー制約（`ON DELETE CASCADE`）で保証し、アプリケーション層での明示的な削除処理は不要とする
- 無効化は物理削除とする。無効化・有効期限切れ・存在しないトークン・発行者が削除済みのいずれも、閲覧者からは同じ「無効なリンク」として扱う

### 閲覧時の返却

- 閲覧時に返すのは、各日の空き/埋まりの枠（開始・終了・区別）、ローカル日付、発行者の表示名、`Timezone` だけとする。予定の ID・タイトル・場所・メモ・URL・タグ・件数は含めない
- 発行・一覧・閲覧で使う「現在時刻」は、リクエストごとにアプリケーション層で1回だけ取得した値をユースケースに渡し、DB の `NOW()` は使わない。有効期限の判定と、各時間帯の可視範囲の判定（閲覧時点以前の除外・閲覧時点の切り上げ）の両方に同じ値を使う

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrFreeBusyLinkNotFound` | 指定したトークンハッシュまたは ID に一致する FreeBusyLink が存在しない、または ID で指定した FreeBusyLink が呼び出しユーザーの発行ではない |
| `ErrFreeBusyLinkExpired` | トークンに一致する FreeBusyLink は見つかったが、`ExpiresAt` を過ぎており失効している |
| `ErrFreeBusyLinkNoteTooLong` | `RecipientNote` が前後の空白を除去した後に Unicode のコードポイント数で 50 を超える |
| `ErrFreeBusyLinkStartDatePast` | `StartDate` が発行時点の `Timezone` の今日より前 |
| `ErrFreeBusyLinkEndBeforeStart` | `EndDate` が `StartDate` より前 |
| `ErrFreeBusyLinkPeriodTooLong` | 期間が 60 日を超える |
| `ErrFreeBusyLinkNoMatchingDay` | 期間・曜日・時間帯を展開した結果が0件 |
| `ErrFreeBusyLinkNoFutureWindow` | 展開した時間帯のうち「終了が発行時点を分単位に切り上げた時刻より後」かつ「開始が `ExpiresAt` より前」のものが1件もない |
| `ErrFreeBusyLinkNoWeekdaySelected` | `Weekdays` が空 |
| `ErrFreeBusyLinkWeekdaysInvalid` | `Weekdays` が月〜日以外の値・重複を含む |
| `ErrFreeBusyLinkTimeWindowInvalid` | `StartMinute`・`EndMinute` が 0〜1440 の 30 分刻みでない、または `StartMinute >= EndMinute` |
| `ErrFreeBusyLinkExpiresAtNotInFuture` | `ExpiresAt` が発行時点以前 |
| `ErrFreeBusyLinkExpiresAtAfterPeriod` | `ExpiresAt` が期間の終了日の翌日 0:00（`Timezone`）より後 |
| `ErrFreeBusyLinkTimezoneInvalid` | `Timezone` が空、100 文字を超える、`"Local"`、または `time.LoadLocation` で解釈できない |

## 関連ドキュメント

- [PRD-015: 空き時間共有](../prd/PRD-015-free-busy-sharing.md)
- [SPEC-015: 空き時間共有仕様](../spec/SPEC-015-free-busy-sharing.md)
- [Event ドメイン](./event.md)
- [EventSubscription ドメイン](./eventsubscription.md)
- [RecurringEventSeries ドメイン](./recurring_event_series.md)
- [ADR-028: 予定共有トークンの生成・保存方式](../adr/ADR-028-event-share-token.md)
- [ADR-036: APIで扱う日時のタイムゾーン](../adr/ADR-036-api-datetime-utc.md)
- [ADR-037: 繰り返し予定の日時計算をサーバーで行う](../adr/ADR-037-recurrence-timezone-calculation.md)
- [ADR-050: 空き時間のリンクの日時計算をサーバーで行う](../adr/ADR-050-free-busy-timezone-calculation.md)
