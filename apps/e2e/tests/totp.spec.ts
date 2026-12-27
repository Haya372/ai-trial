import { expect, test } from '@playwright/test'
import { Authenticator, generateTotp } from '../support/totp'

// RFC 6238 付録B の SHA-1 のテストベクター。8桁の期待値の下6桁が、6桁のコードになる
const RFC6238_SECRET = Buffer.from('12345678901234567890', 'ascii')
const RFC6238_VECTORS: [unixSeconds: number, code: string][] = [
  [59, '287082'],
  [1111111109, '081804'],
  [1111111111, '050471'],
  [1234567890, '005924'],
  [2000000000, '279037'],
]

// RFC6238_SECRET を Base32 にし、画面と同じく4文字ごとに空白で区切ったもの
const DISPLAYED_SECRET = 'GEZD GNBV GY3T QOJQ GEZD GNBV GY3T QOJQ'

test.describe('TOTP', () => {
  for (const [unixSeconds, code] of RFC6238_VECTORS) {
    test(`RFC 6238 のテストベクター（T = ${unixSeconds}）と一致する`, () => {
      expect(generateTotp(RFC6238_SECRET, Math.floor(unixSeconds / 30))).toBe(
        code,
      )
    })
  }

  test('画面に表示された秘密鍵から、現在の時間ステップとその次の時間ステップのコードを順に返す', async () => {
    const authenticator = new Authenticator(DISPLAYED_SECRET)
    const step = Math.floor(Date.now() / 30_000)

    const first = await authenticator.nextCode()
    const second = await authenticator.nextCode()

    // テスト中に時間ステップが変わっても、1回目は呼び出し時点の現在のステップになる
    expect(
      [step, step + 1].map((s) => generateTotp(RFC6238_SECRET, s)),
    ).toContain(first)
    const firstStep =
      generateTotp(RFC6238_SECRET, step) === first ? step : step + 1
    expect(second).toBe(generateTotp(RFC6238_SECRET, firstStep + 1))
  })

  test('Base32 以外の文字を含む秘密鍵は受け付けない', () => {
    expect(() => new Authenticator('GEZD GNB1')).toThrow()
  })
})
