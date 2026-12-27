import { describe, expect, it } from 'vitest'
import type { completeTwoFactorLoginResponse } from '../../api/generated'
import { toTwoFactorLoginOutcome } from './twoFactorLogin'

function response(
  status: number,
  data?: unknown,
): completeTwoFactorLoginResponse {
  return { status, data, headers: new Headers() } as never
}

const user = {
  id: '00000000-0000-4000-8000-000000000001',
  email: 'alice@example.com',
  displayName: 'Alice',
}

describe('toTwoFactorLoginOutcome', () => {
  it('200 ではユーザーを返す', () => {
    const result = toTwoFactorLoginOutcome(response(200, { ...user }))
    expect(result).toEqual({ kind: 'loggedIn', user })
  })

  it('200 で recoveryCodeRemaining がある場合はそれも返す', () => {
    const result = toTwoFactorLoginOutcome(
      response(200, { ...user, recoveryCodeRemaining: 3 }),
    )
    expect(result).toEqual({ kind: 'loggedIn', user, recoveryCodeRemaining: 3 })
  })

  it('200 で recoveryCodeRemaining が 0 の場合は 0 を返す', () => {
    const result = toTwoFactorLoginOutcome(
      response(200, { ...user, recoveryCodeRemaining: 0 }),
    )
    expect(result).toEqual({ kind: 'loggedIn', user, recoveryCodeRemaining: 0 })
  })

  it('200 ではユーザーの id・email・displayName だけを含める', () => {
    const result = toTwoFactorLoginOutcome(
      response(200, { ...user, recoveryCodeRemaining: 3, extraField: 'extra' }),
    )
    if (result.kind !== 'loggedIn') throw new Error('expected loggedIn')
    expect(Object.keys(result.user)).toEqual(['id', 'email', 'displayName'])
  })

  it('401 では mismatch を返す', () => {
    const result = toTwoFactorLoginOutcome(
      response(401, { code: 'UNAUTHORIZED', message: 'x' }),
    )
    expect(result).toEqual({ kind: 'mismatch' })
  })

  it('410 では expired を返す', () => {
    const result = toTwoFactorLoginOutcome(
      response(410, { code: 'GONE', message: 'x' }),
    )
    expect(result).toEqual({ kind: 'expired' })
  })

  it('400 では failed を返す', () => {
    const result = toTwoFactorLoginOutcome(
      response(400, { code: 'VALIDATION_ERROR', message: 'x' }),
    )
    expect(result).toEqual({ kind: 'failed' })
  })

  it('500 では failed を返す', () => {
    const result = toTwoFactorLoginOutcome(
      response(500, { code: 'INTERNAL_ERROR', message: 'x' }),
    )
    expect(result).toEqual({ kind: 'failed' })
  })

  it('413 では failed を返す', () => {
    const result = toTwoFactorLoginOutcome(
      response(413, { code: 'PAYLOAD_TOO_LARGE', message: 'x' }),
    )
    expect(result).toEqual({ kind: 'failed' })
  })
})
