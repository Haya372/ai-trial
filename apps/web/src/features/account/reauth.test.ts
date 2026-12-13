import { describe, expect, it } from 'vitest'
import { isReauthenticated, isReauthRequired } from './reauth'

const until = '2026-12-13T10:10:00Z'
const untilMs = Date.parse(until)

describe('isReauthenticated', () => {
  it('有効期限より前ならtrue', () => {
    expect(isReauthenticated(until, untilMs - 1)).toBe(true)
  })

  it('有効期限ちょうどならfalse', () => {
    expect(isReauthenticated(until, untilMs)).toBe(false)
  })

  it('有効期限より後ならfalse', () => {
    expect(isReauthenticated(until, untilMs + 1)).toBe(false)
  })

  it('有効期限がなければfalse', () => {
    expect(isReauthenticated(undefined, untilMs)).toBe(false)
  })

  it('有効期限が日付として読めなければfalse', () => {
    expect(isReauthenticated('not-a-date', untilMs)).toBe(false)
  })
})

describe('isReauthRequired', () => {
  it('403でcodeがREAUTH_REQUIREDならtrue', () => {
    expect(
      isReauthRequired({
        status: 403,
        data: { code: 'REAUTH_REQUIRED', message: 'Reauthentication required' },
      }),
    ).toBe(true)
  })

  it('403でもcodeが別ならfalse', () => {
    expect(
      isReauthRequired({
        status: 403,
        data: { code: 'FORBIDDEN', message: 'Forbidden' },
      }),
    ).toBe(false)
  })

  it('403以外ならcodeがREAUTH_REQUIREDでもfalse', () => {
    expect(
      isReauthRequired({
        status: 401,
        data: { code: 'REAUTH_REQUIRED', message: '' },
      }),
    ).toBe(false)
  })

  it('ボディがなければfalse', () => {
    expect(isReauthRequired({ status: 403, data: null })).toBe(false)
  })
})
