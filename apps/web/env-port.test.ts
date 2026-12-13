import { describe, expect, it } from 'vitest'
import { portFromEnv } from './env-port.ts'

describe('portFromEnv', () => {
  it('環境変数が未設定なら既定値を返す', () => {
    expect(portFromEnv('WEB_PORT', 5173, {})).toBe(5173)
  })

  it('環境変数が空文字なら既定値を返す', () => {
    expect(portFromEnv('WEB_PORT', 5173, { WEB_PORT: '' })).toBe(5173)
  })

  it('環境変数の値をポート番号として返す', () => {
    expect(portFromEnv('WEB_PORT', 5173, { WEB_PORT: '5273' })).toBe(5273)
  })

  it.each(['abc', '0', '65536', '80.5', '-1', '5173abc'])(
    'ポート番号として不正な値 %s ならエラーにする',
    (value) => {
      expect(() => portFromEnv('WEB_PORT', 5173, { WEB_PORT: value })).toThrow(
        `WEB_PORT must be a port number between 1 and 65535, got "${value}"`,
      )
    },
  )
})
