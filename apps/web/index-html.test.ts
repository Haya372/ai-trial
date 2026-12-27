import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const html = readFileSync(resolve(import.meta.dirname, 'index.html'), 'utf8')
const referrerMeta = '<meta name="referrer" content="no-referrer" />'

describe('index.html', () => {
  // /share/{token}・/free-busy/{token} のようにURLにトークンを含むルートがあり、
  // SPAは全ルートでこのドキュメントを共有するため、Refererでトークンが漏れないようにする
  it('Referrer-Policy を no-referrer にする meta を置く', () => {
    expect(html).toContain(referrerMeta)
  })

  // meta は解析された後のリクエストにだけ効くため、リクエストを発生させる要素より前に置く
  it.each(['<link', '<script'])(
    'referrer の meta を %s より前に置く',
    (tag) => {
      const tagIndex = html.indexOf(tag)
      expect(tagIndex).toBeGreaterThan(-1)
      expect(html.indexOf(referrerMeta)).toBeGreaterThan(-1)
      expect(html.indexOf(referrerMeta)).toBeLessThan(tagIndex)
    },
  )
})
