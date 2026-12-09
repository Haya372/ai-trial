import { describe, expect, it } from 'vitest'
import { formatTime, pad } from './dateFormat'

describe('pad', () => {
  it('1桁の数値は先頭に0を付けて2桁にする', () => {
    expect(pad(5)).toBe('05')
  })

  it('2桁の数値はそのまま返す', () => {
    expect(pad(12)).toBe('12')
  })

  it('0は"00"になる', () => {
    expect(pad(0)).toBe('00')
  })
})

describe('formatTime', () => {
  it('ローカル時刻の時・分を0埋めした HH:mm で返す', () => {
    expect(formatTime(new Date(2026, 11, 8, 9, 5))).toBe('09:05')
  })

  it('0時ちょうどは "00:00" になる', () => {
    expect(formatTime(new Date(2026, 11, 8, 0, 0))).toBe('00:00')
  })
})
