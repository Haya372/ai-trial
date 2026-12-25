import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ValidationErrorDetail } from '../../api/generated'
import {
  defaultIssueFormValues,
  expiresAtForEndDate,
  mapIssueDetails,
  toIssueRequest,
  validateIssueForm,
  type IssueFormValues,
} from './issueForm'

// 月=1, 火=2, ..., 日=7 で固定した初期値のベース
const BASE_VALUES: IssueFormValues = {
  recipientNote: '',
  startDate: '',
  endDate: '',
  weekdays: [1, 2, 3, 4, 5],
  startMinute: 540,
  endMinute: 1080,
  expiresAt: '',
}

function values(overrides: Partial<IssueFormValues>): IssueFormValues {
  return { ...BASE_VALUES, ...overrides }
}

function detail(code: string, field = ''): ValidationErrorDetail {
  return { code: code as never, field, message: '' }
}

// ---- defaultIssueFormValues ------------------------------------------------

describe('defaultIssueFormValues', () => {
  afterEach(() => {
    vi.unstubAllEnvs()
  })

  it('今日が月曜 → 翌週の月〜日（2027-01-11〜2027-01-17）', () => {
    // 2027-01-04 は月曜
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = defaultIssueFormValues(now)
    expect(v.startDate).toBe('2027-01-11')
    expect(v.endDate).toBe('2027-01-17')
    expect(v.weekdays).toEqual([1, 2, 3, 4, 5])
    expect(v.startMinute).toBe(540)
    expect(v.endMinute).toBe(1080)
    expect(v.expiresAt).toBe('2027-01-18T00:00')
  })

  it('今日が水曜 → 翌週の月〜日', () => {
    vi.stubEnv('TZ', 'UTC')
    // 2027-01-06 は水曜
    const now = new Date('2027-01-06T00:00:00Z')
    const v = defaultIssueFormValues(now)
    expect(v.startDate).toBe('2027-01-11')
    expect(v.endDate).toBe('2027-01-17')
  })

  it('今日が日曜 → 翌週の月〜日', () => {
    vi.stubEnv('TZ', 'UTC')
    // 2027-01-10 は日曜
    const now = new Date('2027-01-10T00:00:00Z')
    const v = defaultIssueFormValues(now)
    expect(v.startDate).toBe('2027-01-11')
    expect(v.endDate).toBe('2027-01-17')
  })

  it('年末をまたぐ: 今日が 2026-12-29 (火) → 2027-01-04〜2027-01-10', () => {
    vi.stubEnv('TZ', 'UTC')
    // 2026-12-29 は火曜
    const now = new Date('2026-12-29T00:00:00Z')
    const v = defaultIssueFormValues(now)
    expect(v.startDate).toBe('2027-01-04')
    expect(v.endDate).toBe('2027-01-10')
    expect(v.expiresAt).toBe('2027-01-11T00:00')
  })
})

// ---- expiresAtForEndDate ---------------------------------------------------

describe('expiresAtForEndDate', () => {
  afterEach(() => {
    vi.unstubAllEnvs()
  })

  it('月末の翌日: 2027-01-31 → 2027-02-01T00:00', () => {
    vi.stubEnv('TZ', 'UTC')
    expect(expiresAtForEndDate('2027-01-31')).toBe('2027-02-01T00:00')
  })

  it('年末の翌日: 2026-12-31 → 2027-01-01T00:00', () => {
    vi.stubEnv('TZ', 'UTC')
    expect(expiresAtForEndDate('2026-12-31')).toBe('2027-01-01T00:00')
  })

  it('うるう年の2月末: 2028-02-28 → 2028-02-29T00:00', () => {
    vi.stubEnv('TZ', 'UTC')
    expect(expiresAtForEndDate('2028-02-28')).toBe('2028-02-29T00:00')
  })

  it('空文字列 → null', () => {
    expect(expiresAtForEndDate('')).toBeNull()
  })

  it('不正な値 → null', () => {
    expect(expiresAtForEndDate('not-a-date')).toBeNull()
  })
})

// ---- validateIssueForm ----------------------------------------------------

describe('validateIssueForm', () => {
  afterEach(() => {
    vi.unstubAllEnvs()
  })

  // --- recipientNote ---
  it('宛先メモが50文字 → エラーなし', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      recipientNote: 'あ'.repeat(50),
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.recipientNote).toBeUndefined()
  })

  it('宛先メモが51文字 → noteTooLong', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      recipientNote: 'あ'.repeat(51),
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.recipientNote).toBe('noteTooLong')
  })

  it('サロゲートペアは2コードポイントではなく1コードポイント: 50文字のサロゲートペア → エラーなし', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    // 𠮷 はサロゲートペアだが Unicode 1コードポイント
    const v = values({
      recipientNote: '𠮷'.repeat(50),
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.recipientNote).toBeUndefined()
  })

  it('宛先メモが空白のみ → トリム後0文字でエラーなし', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      recipientNote: '   ',
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.recipientNote).toBeUndefined()
  })

  // --- startDate ---
  it('開始日が空 → periodRequired (startDate)', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.startDate).toBe('periodRequired')
  })

  it('開始日が今日 → エラーなし', () => {
    vi.stubEnv('TZ', 'UTC')
    // today = 2027-01-04
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-04',
      endDate: '2027-01-04',
      expiresAt: '2027-01-05T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.startDate).toBeUndefined()
  })

  it('開始日が今日より前 (昨日) → startDatePast', () => {
    vi.stubEnv('TZ', 'UTC')
    // today = 2027-01-04, yesterday = 2027-01-03
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-03',
      endDate: '2027-01-10',
      expiresAt: '2027-01-11T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.startDate).toBe('startDatePast')
  })

  // --- endDate ---
  it('終了日が空 → periodRequired (endDate)', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '',
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.endDate).toBe('periodRequired')
  })

  it('終了日が開始日と同じ → エラーなし', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-11',
      expiresAt: '2027-01-12T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.endDate).toBeUndefined()
  })

  it('終了日が開始日より前 → endBeforeStart', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-10',
      expiresAt: '2027-01-12T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.endDate).toBe('endBeforeStart')
  })

  // --- period ---
  it('期間がちょうど60日 → エラーなし', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    // 2027-01-11〜2027-03-11 は61日なのでNG。60日は 2027-01-11〜2027-03-11 - 1 = 2027-03-10
    // 2027-01-11 + 59 = 2027-03-11 (1/11, 1/12, ..., 3/11 = 59日後 = 60日間)
    // Jan: 20日 (11〜31), Feb: 28日, Mar: 11日 → 20+28+11 = 59 → 59+1 = 60 days
    // 2027-01-11 to 2027-03-11 = 59 days difference = 60 days inclusive
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-03-11',
      expiresAt: '2027-03-12T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.period).toBeUndefined()
  })

  it('期間が61日以上 → periodTooLong', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    // 2027-01-11〜2027-03-12 = 60日差 = 61日
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-03-12',
      expiresAt: '2027-03-13T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.period).toBe('periodTooLong')
  })

  // --- weekdays ---
  it('曜日が空 → noWeekday', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      weekdays: [],
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.weekdays).toBe('noWeekday')
  })

  it('期間に選んだ曜日の日がない (月のみ、2027-01-12〜2027-01-16) → noMatchingDay', () => {
    vi.stubEnv('TZ', 'UTC')
    // 2027-01-12 は火曜, 2027-01-16 は土曜 → 月曜を含まない
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-12',
      endDate: '2027-01-16',
      weekdays: [1], // 月曜のみ
      expiresAt: '2027-01-17T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.weekdays).toBe('noMatchingDay')
  })

  // --- timeWindow ---
  it('開始≥終了 → invalidTimeWindow', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      startMinute: 540,
      endMinute: 540,
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.timeWindow).toBe('invalidTimeWindow')
  })

  it('0:00〜24:00 → エラーなし', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      startMinute: 0,
      endMinute: 1440,
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.timeWindow).toBeUndefined()
  })

  it('15:00に今日だけ 9:00〜10:00 → noFutureWindow', () => {
    vi.stubEnv('TZ', 'UTC')
    // today is 2027-01-04, now is 15:00 UTC
    const now = new Date('2027-01-04T15:00:00Z')
    const v = values({
      startDate: '2027-01-04',
      endDate: '2027-01-04',
      weekdays: [1], // 2027-01-04 is Monday
      startMinute: 540, // 9:00
      endMinute: 600, // 10:00
      expiresAt: '2027-01-05T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.timeWindow).toBe('noFutureWindow')
  })

  it('17:59:30に今日だけ 9:00〜18:00 → noFutureWindow (切り上げ)', () => {
    vi.stubEnv('TZ', 'UTC')
    // 17:59:30 → nowCeil = 18:00, end of window = 18:00, end <= nowCeil
    const now = new Date('2027-01-04T17:59:30Z')
    const v = values({
      startDate: '2027-01-04',
      endDate: '2027-01-04',
      weekdays: [1], // 2027-01-04 is Monday
      startMinute: 540, // 9:00
      endMinute: 1080, // 18:00
      expiresAt: '2027-01-05T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.timeWindow).toBe('noFutureWindow')
  })

  it('有効期限が時間帯より前 → noFutureWindow', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      startMinute: 540,
      endMinute: 1080,
      // expiresAt は週の開始より前
      expiresAt: '2027-01-10T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.timeWindow).toBe('noFutureWindow')
  })

  // NY: 2027-03-14 2:00〜3:00 はサマータイムで長さ0 → 画面では拒否しない
  it('NY 3月切り替えの日だけ 2:00〜3:00 → noFutureWindow ではなくエラーなし (D1)', () => {
    vi.stubEnv('TZ', 'America/New_York')
    // 2027-03-14 はサマータイム切り替えの日 (spring forward 2:00→3:00)
    // now = 2027-03-14T01:00:00 (local) = 2027-03-14T06:00:00Z
    const now = new Date(2027, 2, 14, 1, 0, 0) // local 1:00 AM on Mar 14
    const v = values({
      startDate: '2027-03-14',
      endDate: '2027-03-14',
      weekdays: [7], // 2027-03-14 is Sunday
      startMinute: 120, // 2:00
      endMinute: 180, // 3:00
      expiresAt: '2027-03-15T00:00',
    })
    const errors = validateIssueForm(v, now)
    // D1: サマータイム切り替えを含む日は画面では拒否しない
    expect(errors.timeWindow).toBeUndefined()
    expect(errors.weekdays).toBeUndefined()
  })

  // Santiago: 切り替え前日 0:00〜24:00
  it('Santiago サマータイム切り替えの前日 (前日の0:00への切り替え) → noFutureWindow ではなくエラーなし', () => {
    vi.stubEnv('TZ', 'America/Santiago')
    // Santiago: 2027-09-05 切り替え (spring forward 0:00→1:00)
    // 切り替えの前日 2027-09-04 の判定 → offset変化でtrueに倒れる
    const now = new Date(2027, 8, 4, 0, 0, 0) // local midnight Sep 4
    // 2027-09-04 は土曜 (Saturday = 6)
    const v = values({
      startDate: '2027-09-04',
      endDate: '2027-09-04',
      weekdays: [6], // 土曜
      startMinute: 0, // 0:00
      endMinute: 1440, // 24:00
      expiresAt: '2027-09-05T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.timeWindow).toBeUndefined()
    expect(errors.weekdays).toBeUndefined()
  })

  // --- expiresAt ---
  it('有効期限が空 → expiresAtRequired', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.expiresAt).toBe('expiresAtRequired')
  })

  it('有効期限が現在時刻以前 → expiresAtNotInFuture', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-04',
      endDate: '2027-01-04',
      weekdays: [1],
      startMinute: 0,
      endMinute: 1440,
      // expiresAt = now exactly
      expiresAt: '2027-01-04T10:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.expiresAt).toBe('expiresAtNotInFuture')
  })

  it('有効期限が期間の終了日の翌日0:00ちょうど → エラーなし', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.expiresAt).toBeUndefined()
  })

  it('有効期限が期間の終了日の翌日0:00を超える → expiresAtAfterPeriod', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:01',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.expiresAt).toBe('expiresAtAfterPeriod')
  })

  // --- 展開の前提が崩れているとき noMatchingDay・noFutureWindow を出さない ---
  it('endBeforeStart があるとき noMatchingDay を出さない', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-17',
      endDate: '2027-01-11', // end before start
      weekdays: [1],
      startMinute: 540,
      endMinute: 1080,
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.endDate).toBe('endBeforeStart')
    expect(errors.weekdays).toBeUndefined()
  })

  it('periodTooLong があるとき noMatchingDay を出さない', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-03-13', // 61 days
      weekdays: [1],
      startMinute: 540,
      endMinute: 1080,
      expiresAt: '2027-03-14T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.period).toBe('periodTooLong')
    expect(errors.weekdays).toBeUndefined()
  })

  it('noWeekday があるとき noFutureWindow を出さない', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      weekdays: [],
      startMinute: 540,
      endMinute: 1080,
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.weekdays).toBe('noWeekday')
    expect(errors.timeWindow).toBeUndefined()
  })

  it('invalidTimeWindow があるとき noFutureWindow を出さない', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      startMinute: 1080,
      endMinute: 540, // start >= end
      expiresAt: '2027-01-18T00:00',
    })
    const errors = validateIssueForm(v, now)
    expect(errors.timeWindow).toBe('invalidTimeWindow')
  })

  it('複数の入力欄に同時にエラーが出る', () => {
    vi.stubEnv('TZ', 'UTC')
    const now = new Date('2027-01-04T10:00:00Z')
    const v = values({
      recipientNote: 'あ'.repeat(51), // noteTooLong
      startDate: '', // periodRequired
      endDate: '',
      weekdays: [], // noWeekday
      startMinute: 1080,
      endMinute: 540, // invalidTimeWindow
      expiresAt: '', // expiresAtRequired
    })
    const errors = validateIssueForm(v, now)
    expect(errors.recipientNote).toBe('noteTooLong')
    expect(errors.startDate).toBe('periodRequired')
    expect(errors.weekdays).toBe('noWeekday')
    expect(errors.timeWindow).toBe('invalidTimeWindow')
    expect(errors.expiresAt).toBe('expiresAtRequired')
  })
})

// ---- toIssueRequest --------------------------------------------------------

describe('toIssueRequest', () => {
  it('宛先メモをトリムし、空なら省略する', () => {
    const v = values({
      recipientNote: '  ',
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const req = toIssueRequest(v, 'UTC')
    expect(req.recipientNote).toBeUndefined()
  })

  it('宛先メモをトリムして含める', () => {
    const v = values({
      recipientNote: '  田中さん  ',
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const req = toIssueRequest(v, 'UTC')
    expect(req.recipientNote).toBe('田中さん')
  })

  it('expiresAt をローカル→UTC (末尾Z) に変換する', () => {
    vi.stubEnv('TZ', 'Asia/Tokyo')
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00', // JST 00:00 = UTC 15:00前日
    })
    const req = toIssueRequest(v, 'Asia/Tokyo')
    // 2027-01-18T00:00 JST = 2027-01-17T15:00:00.000Z
    expect(req.expiresAt).toBe('2027-01-17T15:00:00.000Z')
    vi.unstubAllEnvs()
  })

  it('曜日を昇順で含める', () => {
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      weekdays: [5, 1, 3],
      expiresAt: '2027-01-18T00:00',
    })
    const req = toIssueRequest(v, 'UTC')
    expect(req.weekdays).toEqual([1, 3, 5])
  })

  it('timezone を含める', () => {
    const v = values({
      startDate: '2027-01-11',
      endDate: '2027-01-17',
      expiresAt: '2027-01-18T00:00',
    })
    const req = toIssueRequest(v, 'America/New_York')
    expect(req.timezone).toBe('America/New_York')
  })
})

// ---- mapIssueDetails -------------------------------------------------------

describe('mapIssueDetails', () => {
  it('NOTE_TOO_LONG → recipientNote: noteTooLong', () => {
    const result = mapIssueDetails([detail('NOTE_TOO_LONG')])
    expect(result.fieldErrors.recipientNote).toBe('noteTooLong')
    expect(result.hasUnmapped).toBe(false)
  })

  it('START_DATE_PAST → startDate: startDatePast', () => {
    const result = mapIssueDetails([detail('START_DATE_PAST')])
    expect(result.fieldErrors.startDate).toBe('startDatePast')
    expect(result.hasUnmapped).toBe(false)
  })

  it('END_BEFORE_START → endDate: endBeforeStart', () => {
    const result = mapIssueDetails([detail('END_BEFORE_START')])
    expect(result.fieldErrors.endDate).toBe('endBeforeStart')
    expect(result.hasUnmapped).toBe(false)
  })

  it('PERIOD_TOO_LONG → period: periodTooLong', () => {
    const result = mapIssueDetails([detail('PERIOD_TOO_LONG')])
    expect(result.fieldErrors.period).toBe('periodTooLong')
    expect(result.hasUnmapped).toBe(false)
  })

  it('NO_WEEKDAY_SELECTED → weekdays: noWeekday', () => {
    const result = mapIssueDetails([detail('NO_WEEKDAY_SELECTED')])
    expect(result.fieldErrors.weekdays).toBe('noWeekday')
    expect(result.hasUnmapped).toBe(false)
  })

  it('NO_MATCHING_DAY → weekdays: noMatchingDay', () => {
    const result = mapIssueDetails([detail('NO_MATCHING_DAY')])
    expect(result.fieldErrors.weekdays).toBe('noMatchingDay')
    expect(result.hasUnmapped).toBe(false)
  })

  it('INVALID_TIME_WINDOW → timeWindow: invalidTimeWindow', () => {
    const result = mapIssueDetails([detail('INVALID_TIME_WINDOW')])
    expect(result.fieldErrors.timeWindow).toBe('invalidTimeWindow')
    expect(result.hasUnmapped).toBe(false)
  })

  it('NO_FUTURE_WINDOW → timeWindow: noFutureWindow', () => {
    const result = mapIssueDetails([detail('NO_FUTURE_WINDOW')])
    expect(result.fieldErrors.timeWindow).toBe('noFutureWindow')
    expect(result.hasUnmapped).toBe(false)
  })

  it('EXPIRES_AT_NOT_IN_FUTURE → expiresAt: expiresAtNotInFuture', () => {
    const result = mapIssueDetails([detail('EXPIRES_AT_NOT_IN_FUTURE')])
    expect(result.fieldErrors.expiresAt).toBe('expiresAtNotInFuture')
    expect(result.hasUnmapped).toBe(false)
  })

  it('EXPIRES_AT_AFTER_PERIOD → expiresAt: expiresAtAfterPeriod', () => {
    const result = mapIssueDetails([detail('EXPIRES_AT_AFTER_PERIOD')])
    expect(result.fieldErrors.expiresAt).toBe('expiresAtAfterPeriod')
    expect(result.hasUnmapped).toBe(false)
  })

  it('INVALID_TIMEZONE → hasUnmapped = true', () => {
    const result = mapIssueDetails([detail('INVALID_TIMEZONE')])
    expect(result.hasUnmapped).toBe(true)
  })

  it('INVALID_WEEKDAYS → hasUnmapped = true', () => {
    const result = mapIssueDetails([detail('INVALID_WEEKDAYS')])
    expect(result.hasUnmapped).toBe(true)
  })

  it('未対応のcode → hasUnmapped = true', () => {
    const result = mapIssueDetails([detail('UNKNOWN_CODE')])
    expect(result.hasUnmapped).toBe(true)
  })

  it('details が undefined → 空のエラー・hasUnmapped = false', () => {
    const result = mapIssueDetails(undefined)
    expect(result.fieldErrors).toEqual({})
    expect(result.hasUnmapped).toBe(false)
  })

  it('details が空配列 → 空のエラー・hasUnmapped = false', () => {
    const result = mapIssueDetails([])
    expect(result.fieldErrors).toEqual({})
    expect(result.hasUnmapped).toBe(false)
  })

  it('同じ入力欄に複数の code → 表の上にあるものを出す (NO_WEEKDAY_SELECTED と NO_MATCHING_DAY → noWeekday)', () => {
    const result = mapIssueDetails([
      detail('NO_MATCHING_DAY'),
      detail('NO_WEEKDAY_SELECTED'),
    ])
    expect(result.fieldErrors.weekdays).toBe('noWeekday')
    expect(result.hasUnmapped).toBe(false)
  })

  it('同じ入力欄に複数の code (逆順) → 表の上にあるものを出す', () => {
    const result = mapIssueDetails([
      detail('NO_WEEKDAY_SELECTED'),
      detail('NO_MATCHING_DAY'),
    ])
    expect(result.fieldErrors.weekdays).toBe('noWeekday')
    expect(result.hasUnmapped).toBe(false)
  })

  it('入力欄に対応する code と未対応の code が混在 → 両方反映', () => {
    const result = mapIssueDetails([
      detail('NOTE_TOO_LONG'),
      detail('INVALID_TIMEZONE'),
    ])
    expect(result.fieldErrors.recipientNote).toBe('noteTooLong')
    expect(result.hasUnmapped).toBe(true)
  })
})
