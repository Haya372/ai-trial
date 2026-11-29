import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { CalendarEventContent } from './CalendarEventContent'

describe('CalendarEventContent', () => {
  it('タイトルを表示する', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent timeText="" title="チームミーティング" />,
    )
    expect(html).toContain('チームミーティング')
  })

  it('時刻テキストを表示する', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent timeText="10:00" title="ミーティング" />,
    )
    expect(html).toContain('10:00')
  })

  it('tagColorsが未指定の場合、ドットコンテナを表示しない', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent timeText="10:00" title="ミーティング" />,
    )
    expect(html).not.toContain('calendar-event-tag-dots')
  })

  it('tagColorsが1個の場合、ドットコンテナを表示しない（先頭タグは背景色）', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent
        timeText="10:00"
        title="ミーティング"
        tagColors={['red']}
      />,
    )
    expect(html).not.toContain('calendar-event-tag-dots')
  })

  it('tagColorsが3個の場合、2番目以降の2個のドットを付与順に描画する', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent
        timeText="10:00"
        title="ミーティング"
        tagColors={['red', 'blue', 'green']}
      />,
    )
    // 2番目: blue, 3番目: green の順でドットが並ぶ
    const blueIdx = html.indexOf('var(--tag-blue-bg)')
    const greenIdx = html.indexOf('var(--tag-green-bg)')
    expect(blueIdx).toBeGreaterThan(-1)
    expect(greenIdx).toBeGreaterThan(-1)
    expect(blueIdx).toBeLessThan(greenIdx)
  })

  it('ドット列コンテナがaria-hidden="true"である', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent
        timeText="10:00"
        title="ミーティング"
        tagColors={['red', 'blue']}
      />,
    )
    expect(html).toContain('data-slot="calendar-event-tag-dots"')
    expect(html).toContain('aria-hidden="true"')
  })

  it('ドット列コンテナに省略用クラス（1行分の高さ・flex-wrap・overflow-hidden）が付いている', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent
        timeText="10:00"
        title="ミーティング"
        tagColors={['red', 'blue']}
      />,
    )
    // 高さを1行分に固定しないと、折り返したドットが隠れず省略にならない。
    // ドット(8px)の外側に付ける1pxの縁取りが切れないよう、1px余白を含めた10pxにする
    expect(html).toMatch(
      /data-slot="calendar-event-tag-dots"[^>]*class="[^"]*\bh-2\.5\b[^"]*\bp-px\b/,
    )
    expect(html).toContain('overflow-hidden')
    expect(html).toContain('flex-wrap')
  })

  it('timeClass・titleClassを時刻・タイトルの要素に適用する', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent
        timeText="10:00"
        title="ミーティング"
        timeClass="fc-time"
        titleClass="fc-title"
      />,
    )
    expect(html).toContain('<div class="fc-time">10:00</div>')
    expect(html).toContain('<div class="fc-title">ミーティング</div>')
  })

  it('時刻とタイトルをラッパーで包まず兄弟要素として返す', () => {
    // FullCalendar のテーマは event inner の直下の子要素に間隔・縦並び・省略のスタイルを当てるため
    const html = renderToStaticMarkup(
      <CalendarEventContent
        timeText="10:00"
        title="ミーティング"
        timeClass="fc-time"
        titleClass="fc-title"
      />,
    )
    expect(html).toBe(
      '<div class="fc-time">10:00</div><div class="fc-title">ミーティング</div>',
    )
  })
  it('isRecurringの場合、ラベル付きの繰り返しアイコンを表示する', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent
        timeText="10:00"
        title="ミーティング"
        isRecurring
        recurringLabel="繰り返し予定"
      />,
    )
    expect(html).toContain('calendar-event-recurring-icon')
    expect(html).toContain('role="img"')
    expect(html).toContain('aria-label="繰り返し予定"')
  })

  it('recurringLabelがない場合、アイコンを読み上げ対象から外す', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent
        timeText="10:00"
        title="ミーティング"
        isRecurring
      />,
    )
    expect(html).toContain('calendar-event-recurring-icon')
    expect(html).toContain('aria-hidden="true"')
    expect(html).not.toContain('role="img"')
  })

  it('isRecurringでない場合、繰り返しアイコンを表示しない', () => {
    const html = renderToStaticMarkup(
      <CalendarEventContent timeText="10:00" title="ミーティング" />,
    )
    expect(html).not.toContain('calendar-event-recurring-icon')
  })
})
