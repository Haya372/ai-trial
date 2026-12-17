import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  clearReauthState,
  saveReauthState,
  takeReauthState,
} from './reauthStorage'

const PURPOSE_KEY = 'reauth.purpose'
const OPERATION_KEY = 'reauth.operation'

afterEach(() => {
  vi.restoreAllMocks()
  window.sessionStorage.clear()
})

describe('reauthStorage', () => {
  it('保存した用途と操作の種類を別のキーに書き込む', () => {
    saveReauthState('withdrawal')
    expect(window.sessionStorage.getItem(PURPOSE_KEY)).toBe('reauth')
    expect(window.sessionStorage.getItem(OPERATION_KEY)).toBe('withdrawal')
  })

  it('保存した操作の種類を取り出し、用途と操作の種類を両方削除する', () => {
    saveReauthState('emailChange')
    expect(takeReauthState()).toEqual({ operation: 'emailChange' })
    expect(window.sessionStorage.getItem(PURPOSE_KEY)).toBeNull()
    expect(window.sessionStorage.getItem(OPERATION_KEY)).toBeNull()
  })

  it('用途がなければnullを返し、残っていた操作の種類も削除する', () => {
    window.sessionStorage.setItem(OPERATION_KEY, 'withdrawal')
    expect(takeReauthState()).toBeNull()
    expect(window.sessionStorage.getItem(OPERATION_KEY)).toBeNull()
  })

  it('用途がreauth以外の値ならnullを返す', () => {
    window.sessionStorage.setItem(PURPOSE_KEY, 'login')
    window.sessionStorage.setItem(OPERATION_KEY, 'withdrawal')
    expect(takeReauthState()).toBeNull()
    expect(window.sessionStorage.getItem(PURPOSE_KEY)).toBeNull()
  })

  it('用途があり操作の種類がなければ、操作をnullにして返す', () => {
    window.sessionStorage.setItem(PURPOSE_KEY, 'reauth')
    expect(takeReauthState()).toEqual({ operation: null })
  })

  it('操作の種類が知らない値なら、操作をnullにして返す', () => {
    window.sessionStorage.setItem(PURPOSE_KEY, 'reauth')
    window.sessionStorage.setItem(OPERATION_KEY, 'passwordChange')
    expect(takeReauthState()).toEqual({ operation: null })
    expect(window.sessionStorage.getItem(OPERATION_KEY)).toBeNull()
  })

  it('clearReauthStateで用途と操作の種類を両方削除する', () => {
    saveReauthState('passwordSetup')
    clearReauthState()
    expect(window.sessionStorage.getItem(PURPOSE_KEY)).toBeNull()
    expect(window.sessionStorage.getItem(OPERATION_KEY)).toBeNull()
  })

  it('sessionStorageが例外を投げても外に出さず、取り出しはnullを返す', () => {
    const fail = () => {
      throw new DOMException('blocked', 'SecurityError')
    }
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(fail)
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(fail)
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(fail)
    expect(() => saveReauthState('withdrawal')).not.toThrow()
    expect(() => clearReauthState()).not.toThrow()
    expect(takeReauthState()).toBeNull()
  })
})
