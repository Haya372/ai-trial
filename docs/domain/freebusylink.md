# FreeBusyLink ドメイン

## 概要

発行者のカレンダーの空き時間を、期間・曜日・時間帯で区切ってリンクで共有するためのドメイン。リンクを開いたログインユーザーには、指定範囲内に発行者の予定がある時間帯を「埋まり」、それ以外を「空き」として表示する。予定のタイトル・場所・メモ・URL・タグ・件数はドメインの外に出さない。

発行時にクライアントが期間・曜日・時間帯を発行者のタイムゾーンでUTC時間帯の配列に展開して送り、サーバーはそれをそのまま保存・判定に使う（タイムゾーン名を解釈しない）。[ADR-036](../adr/ADR-036-api-datetime-utc.md) 決定3「ローカルの区切りはクライアントで計算してUTCで送る」の範囲内の設計。

## 用語定義

| 用語 | 説明 |
|---|---|
| FreeBusyLink | 空き時間のリンク1件を表す集約ルート。発行者ID・トークンハッシュ・一覧表示用の値（宛先メモ・期間の開始日・終了日・曜日・時間帯・タイムゾーン名）・期間のUTC終了・有効期限・発行日時・`FreeBusyLinkWindow` の集合を持つ |
| FreeBusyLinkWindow | `FreeBusyLink` 集約に属するエンティティ。閲覧時の埋まり判定に使うUTC時間帯1件（発行者ローカル日付 `Date`・UTC の `StartAt`・`EndAt`）を表す |
| トークン (token) | 閲覧URL（`/free-busy/{token}`）に含まれる平文の値。発行時に一度だけ払い出し、DBには保存しない |
| トークンハッシュ (token_hash) | トークンのSHA-256ハッシュ値。DBにはこの値だけを保存し、閲覧時はリクエストされたトークンをハッシュ化して照合する（[ADR-028](../adr/ADR-028-event-share-token.md)） |
| 期間 (StartDate / EndDate) | リンクが対象とする日付の範囲。発行者のタイムゾーンのローカル日付。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| 期間のUTC開始 (PeriodStartAt) | 期間の開始日 0:00（発行者のタイムゾーン）をUTCに変換した値。クライアントが発行時に計算して送る。発行リクエストの `FreeBusyLinkWindow` の範囲の検証にだけ使い、保存しない（集約は持たない） |
| 期間のUTC終了 (PeriodEndAt) | 期間の終了日の翌日 0:00（発行者のタイムゾーン）をUTCに変換した値。クライアントが発行時に計算して送る。有効期限の上限判定・全期間が過去になったかの判定に使う |
| 曜日 (Weekdays) | 期間の中で対象とする曜日の集合。月〜日から1つ以上を選ぶ。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| 時間帯 (StartMinute / EndMinute) | 1日の中で対象とする時刻の範囲。0:00 を基準にした分で表し、30 分刻みで `StartMinute < EndMinute`。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない） |
| タイムゾーン (Timezone) | 発行時の端末のIANAタイムゾーン名（例: `Asia/Tokyo`）。1〜100文字の文字列として保持し、サーバーは意味を解釈しない（一覧・閲覧の表示にそのまま使う） |
| 宛先メモ (RecipientNote) | 発行者だけが一覧で見る、誰に渡したかのメモ。前後の空白を除去したうえで 0〜50 文字 |
| 有効期限 (ExpiresAt) | リンクが閲覧できる期限。`ExpiresAt` ちょうどの時刻は失効扱いとする |

## ビジネスルール

- トークンは `crypto/rand` による 32 バイトのランダム値を base64url（パディングなし）でエンコードして生成する（[ADR-028](../adr/ADR-028-event-share-token.md) と同じ方式）
- 平文トークンは DB に保存しない。DB にはトークンの SHA-256 ハッシュ値だけを保存する
- `RecipientNote` は前後の空白を除去した値を保存し、除去後に空なら未入力（空文字列）として扱う
- `StartDate` は発行時点の `Timezone` のローカル日付（今日）以降、`EndDate` は `StartDate` 以降で、`StartDate` と `EndDate` を含めて最大 60 日とする。サーバーは `StartDate`・`EndDate` を形式・範囲（`EndDate` が `StartDate` 以降・60 日以内）と `FreeBusyLinkWindow` の `Date` が範囲内かの検証に使う。「`StartDate` が今日以降か」はローカル日付が必要なため、クライアントだけが判定する。閲覧時の埋まり判定には使わない
- `Weekdays` は月〜日の7つから1つ以上を含む。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない）
- `StartMinute`・`EndMinute` はともに 0〜1440 の 30 分刻み（30 の倍数）で、`StartMinute < EndMinute` を満たす。表示用（形式・範囲はサーバーが検証するが、閲覧時の埋まり判定には使わない）
- 時間帯は発行時の端末のタイムゾーンの壁時計時刻として扱う。クライアントが発行時に期間・曜日・時間帯を展開してUTC時間帯の配列（`FreeBusyLinkWindow` の集合、最大 60 件）に変換してからサーバーに送る
- `FreeBusyLinkWindow` は次を満たす
  - 1件の `FreeBusyLink` あたり 1〜60 件
  - `Date` 昇順、`Date` の重複なし
  - 各要素で `StartAt < EndAt`
  - `StartAt`・`EndAt` は分単位（秒・小数秒が0）。閲覧時点を分単位に切り上げて枠を切り出すため、分未満の端数があると開始が終了より後の枠ができる
  - 次の要素の `StartAt` は前の要素の `EndAt` 以上（時間帯どうしが重ならない）。1件の長さに上限は設けない（サマータイムの切り替えの日は1日の長さが地域ごとに変わるため、1日1件・重ならない・期間の範囲内という条件で長さを抑える）
  - 各要素の `StartAt`・`EndAt` が、発行リクエストの `PeriodStartAt` と `PeriodEndAt` の範囲内（発行時だけ検証する。`PeriodStartAt` は保存しないため、リポジトリから復元した集約では検証しない）
  - `Date` は親リンクの `StartDate` と `EndDate` の範囲内
  - 少なくとも1件の `EndAt` が発行時点より後（すべて過去の時間帯だけのリンクは発行できない）
- クライアントが展開するときに、ローカル時刻に存在しない時刻（サマータイムの切り替えでとばされる時刻）に当たった場合は直後の存在する時刻として、重複する時刻（切り替えで2回現れる時刻）に当たった場合は早いほうの時刻として扱う。この扱いで開始と終了が同じ時刻になった時間帯（時間帯がとばされる時刻の中に収まる日）は、展開から除く
- サーバーは、`FreeBusyLinkWindow` の集合が表示用の値（期間・`Weekdays`・時間帯）を正しく展開したものかを検証しない（`Timezone` を解釈しないため）。展開はクライアントの責任とし、両者がずれた場合も閲覧時は `FreeBusyLinkWindow` で判定する
- サーバーは `Timezone` の意味を解釈しない（長さ 1〜100 文字の非空文字列であることだけを検証する）。発行後に `Timezone` のタイムゾーン規則が変わっても、保存済みの `FreeBusyLinkWindow` の UTC 値でそのまま判定する
- `ExpiresAt` は発行時点より後、かつ `PeriodEndAt` 以下とする。`ExpiresAt` ちょうどの時刻は失効扱い（有効期限を含まない）
- `PeriodEndAt` は発行時点より後でなければならない（期間が全部過去のリンクは発行できない）
- 有効なリンクの件数に上限は設けない（発行時のUI 側で一覧性に注意するだけで、サーバーは件数で発行を拒否しない）
- 発行後に `RecipientNote`・期間・`Weekdays`・時間帯・`Timezone`・`ExpiresAt`・`FreeBusyLinkWindow` は変更できない。変えたい場合は無効化して発行し直す
- 発行者が削除されたら、その FreeBusyLink とその `FreeBusyLinkWindow` も合わせて削除される。この削除はインフラ層の外部キー制約（`ON DELETE CASCADE`）で保証し、アプリケーション層での明示的な削除処理は不要とする
- 無効化は物理削除とする。無効化・有効期限切れ・存在しないトークン・発行者が削除済みのいずれも、閲覧者からは同じ「無効なリンク」として扱う
- 閲覧時に返すのは、各日の空き/埋まりの枠（開始・終了・区別）、発行者ローカル日付、発行者の表示名、`Timezone` だけとする。予定の ID・タイトル・場所・メモ・URL・タグ・件数は含めない

## エラー

| エラー | 発生条件 |
|---|---|
| `ErrFreeBusyLinkNotFound` | 指定したトークンハッシュまたは ID に一致する FreeBusyLink が存在しない、または ID で指定した FreeBusyLink が呼び出しユーザーの発行ではない |
| `ErrFreeBusyLinkExpired` | トークンに一致する FreeBusyLink は見つかったが、`ExpiresAt` を過ぎており失効している |
| `ErrFreeBusyLinkNoteTooLong` | `RecipientNote` が前後の空白を除去した後に 50 文字を超える |
| `ErrFreeBusyLinkPeriodInvalid` | `EndDate` が `StartDate` より前、期間が 60 日を超える、`PeriodStartAt >= PeriodEndAt`、または `PeriodEndAt` が発行時点以前、または `PeriodStartAt`・`PeriodEndAt` が分単位でない |
| `ErrFreeBusyLinkNoWeekdaySelected` | `Weekdays` が空 |
| `ErrFreeBusyLinkWeekdaysInvalid` | `Weekdays` が月〜日以外の値・重複を含む |
| `ErrFreeBusyLinkTimeWindowInvalid` | `StartMinute`・`EndMinute` が 0〜1440 の 30 分刻みでない、または `StartMinute >= EndMinute` |
| `ErrFreeBusyLinkExpiresAtInvalid` | `ExpiresAt` が発行時点以前、または `PeriodEndAt` より後 |
| `ErrFreeBusyLinkTimezoneInvalid` | `Timezone` が空、または 100 文字を超える（長さ・空の形式チェックのみ） |
| `ErrFreeBusyLinkWindowsInvalid` | `FreeBusyLinkWindow` の配列が空・61 件以上、要素の `StartAt >= EndAt`、前の要素と重なる（`StartAt` が前の要素の `EndAt` より前）、`StartAt`・`EndAt` が `PeriodStartAt`〜`PeriodEndAt` の範囲外、`Date` が `StartDate`〜`EndDate` の範囲外、または `Date` が昇順でない・重複、または `StartAt`・`EndAt` が分単位でない、またはすべての `EndAt` が発行時点以前 |

## 関連ドキュメント

- [PRD-015: 空き時間共有](../prd/PRD-015-free-busy-sharing.md)
- [SPEC-015: 空き時間共有仕様](../spec/SPEC-015-free-busy-sharing.md)
- [Event ドメイン](./event.md)
- [EventSubscription ドメイン](./eventsubscription.md)
- [ADR-028: 予定共有トークンの生成・保存方式](../adr/ADR-028-event-share-token.md)
- [ADR-036: APIで扱う日時のタイムゾーン](../adr/ADR-036-api-datetime-utc.md)
