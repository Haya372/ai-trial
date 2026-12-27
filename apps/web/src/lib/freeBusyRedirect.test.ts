import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  saveSSORedirect,
  takeSSORedirect,
  toFreeBusyRedirect,
} from './freeBusyRedirect'

const KEY = 'sso.redirect'

afterEach(() => {
  vi.restoreAllMocks()
  window.sessionStorage.clear()
})

describe('toFreeBusyRedirect', () => {
  it.each(['/free-busy/abc', '/free-busy/AZaz09_-'])(
    '空き時間の閲覧画面のパス %s ならそのまま返す',
    (value) => {
      expect(toFreeBusyRedirect(value)).toBe(value)
    },
  )

  it.each([
    undefined,
    '',
    'https://example.com',
    '//example.com',
    '/settings/account',
    '/free-busy/',
    '/free-busy/../settings/account',
    '/free-busy/abc?x=1',
    '/free-busy/abc#x',
    '/free-busy/abc/',
    'x/free-busy/abc',
    '/free-busy/abc\n',
  ])('従わない値 %j ならundefinedを返す', (value) => {
    expect(toFreeBusyRedirect(value)).toBeUndefined()
  })
})

describe('saveSSORedirect', () => {
  it('従う値を保存する', () => {
    saveSSORedirect('/free-busy/abc')
    expect(window.sessionStorage.getItem(KEY)).toBe('/free-busy/abc')
  })

  it('値がなければ、残っていたパスを削除する', () => {
    window.sessionStorage.setItem(KEY, '/free-busy/old')
    saveSSORedirect(undefined)
    expect(window.sessionStorage.getItem(KEY)).toBeNull()
  })

  it('従わない値は保存せず、残っていたパスを削除する', () => {
    window.sessionStorage.setItem(KEY, '/free-busy/old')
    saveSSORedirect('/settings/account')
    expect(window.sessionStorage.getItem(KEY)).toBeNull()
  })

  it('sessionStorageが使えなくても例外を投げない', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(() => saveSSORedirect('/free-busy/abc')).not.toThrow()
  })
})

describe('takeSSORedirect', () => {
  it('保存したパスを返して削除する', () => {
    window.sessionStorage.setItem(KEY, '/free-busy/abc')
    expect(takeSSORedirect()).toBe('/free-busy/abc')
    expect(window.sessionStorage.getItem(KEY)).toBeNull()
  })

  it('保存したパスがなければundefinedを返す', () => {
    expect(takeSSORedirect()).toBeUndefined()
  })

  it('保存した値が従わない値ならundefinedを返し、削除する', () => {
    window.sessionStorage.setItem(KEY, '/settings/account')
    expect(takeSSORedirect()).toBeUndefined()
    expect(window.sessionStorage.getItem(KEY)).toBeNull()
  })

  it('sessionStorageが使えなければundefinedを返す', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(takeSSORedirect()).toBeUndefined()
  })
})
