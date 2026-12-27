import { describe, expect, it } from 'vitest'
import html from '../index.html?raw'

// ソースの index.html だけを確かめる。vite dev が <head> の先頭に挿入する /@vite/client などは
// meta より前になるが、同一オリジンへの開発時だけのリクエストのため対象にしない
const head = new DOMParser().parseFromString(html, 'text/html').head

describe('index.html', () => {
  // /share/{token}・/free-busy/{token} のようにURLにトークンを含むルートがあり、
  // SPAは全ルートでこのドキュメントを共有するため、Refererでトークンが漏れないようにする
  it('Referrer-Policy を no-referrer にする meta を置く', () => {
    expect(
      head.querySelector('meta[name="referrer"]')?.getAttribute('content'),
    ).toBe('no-referrer')
  })

  // meta は解析された後のリクエストにだけ効くため、リクエストを発生させうる要素より前に置く
  it('<meta charset> 以外の <head> の子要素を referrer の meta より後に置く', () => {
    const children = [...head.children].filter(
      (element) => !element.matches('meta[charset]'),
    )
    expect(children[0]?.matches('meta[name="referrer"]')).toBe(true)
  })
})
