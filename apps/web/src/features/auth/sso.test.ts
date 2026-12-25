import { describe, expect, it } from 'vitest'
import type {
  completeSSOAuthorizationResponse,
  completeSSOLinkResponse,
} from '../../api/generated'
import {
  readSSOCallbackParams,
  toSSOCallbackOutcome,
  toSSOReauthCallbackOutcome,
  toSSOLinkSubmitOutcome,
} from './sso'

function response(status: number, data: unknown) {
  return {
    status,
    data,
    headers: new Headers(),
  } as completeSSOAuthorizationResponse
}

describe('readSSOCallbackParams', () => {
  it('reads code and state', () => {
    expect(readSSOCallbackParams('?code=abc&state=xyz')).toEqual({
      kind: 'code',
      code: 'abc',
      state: 'xyz',
    })
  })

  it('reads error even when code is also present', () => {
    expect(
      readSSOCallbackParams('?error=access_denied&state=xyz&code=abc'),
    ).toEqual({ kind: 'error', error: 'access_denied' })
  })

  it('returns none when the query is empty', () => {
    expect(readSSOCallbackParams('')).toEqual({ kind: 'none' })
  })

  it('returns none when state is missing', () => {
    expect(readSSOCallbackParams('?code=abc')).toEqual({ kind: 'none' })
  })

  it('returns none when code is empty', () => {
    expect(readSSOCallbackParams('?code=&state=xyz')).toEqual({ kind: 'none' })
  })
})

describe('toSSOCallbackOutcome', () => {
  it.each(['logged_in', 'registered'])(
    'returns session for 200 %s',
    (status) => {
      expect(toSSOCallbackOutcome(response(200, { status }))).toEqual({
        kind: 'session',
      })
    },
  )

  it('returns link for 200 link_required', () => {
    expect(
      toSSOCallbackOutcome(
        response(200, { status: 'link_required', email: 'a@example.com' }),
      ),
    ).toEqual({ kind: 'link' })
  })

  it('returns failed for an unknown 200 status', () => {
    expect(toSSOCallbackOutcome(response(200, { status: 'other' }))).toEqual({
      kind: 'login',
      ssoError: 'failed',
    })
  })

  it.each([
    ['SSO_STATE_INVALID', 'stateInvalid'],
    ['SSO_EMAIL_UNVERIFIED', 'emailUnverified'],
  ])('maps 400 %s to %s', (detailCode, ssoError) => {
    expect(
      toSSOCallbackOutcome(
        response(400, {
          code: 'VALIDATION_ERROR',
          message: 'x',
          details: [{ field: 'state', code: detailCode, message: 'x' }],
        }),
      ),
    ).toEqual({ kind: 'login', ssoError })
  })

  it('maps 400 without details to failed', () => {
    expect(
      toSSOCallbackOutcome(
        response(400, { code: 'VALIDATION_ERROR', message: 'x', details: [] }),
      ),
    ).toEqual({ kind: 'login', ssoError: 'failed' })
  })

  it('maps 409 SSO_EMAIL_ANOTHER_METHOD to emailAnotherMethod', () => {
    expect(
      toSSOCallbackOutcome(
        response(409, {
          code: 'CONFLICT',
          message: 'x',
          details: [{ code: 'SSO_EMAIL_ANOTHER_METHOD', message: 'x' }],
        }),
      ),
    ).toEqual({ kind: 'login', ssoError: 'emailAnotherMethod' })
  })

  it('maps 409 without the detail code to failed', () => {
    expect(
      toSSOCallbackOutcome(
        response(409, { code: 'CONFLICT', message: 'x', details: [] }),
      ),
    ).toEqual({ kind: 'login', ssoError: 'failed' })
  })

  it.each([
    [502, { code: 'IDP_ERROR', message: 'x' }],
    [500, { code: 'INTERNAL_ERROR', message: 'x' }],
    [503, {}],
  ])('maps %i to failed', (status, data) => {
    expect(toSSOCallbackOutcome(response(status, data))).toEqual({
      kind: 'login',
      ssoError: 'failed',
    })
  })
})

describe('toSSOCallbackOutcome (reauthenticated)', () => {
  it('returns reauthenticated for 200 reauthenticated', () => {
    expect(
      toSSOCallbackOutcome(response(200, { status: 'reauthenticated' })),
    ).toEqual({ kind: 'reauthenticated' })
  })
})

describe('toSSOReauthCallbackOutcome', () => {
  function detail(status: number, code: string) {
    return response(status, {
      code: status === 409 ? 'CONFLICT' : 'VALIDATION_ERROR',
      message: 'x',
      details: [{ field: '', code, message: 'x' }],
    })
  }

  it('returns reauthenticated for 200 reauthenticated', () => {
    expect(
      toSSOReauthCallbackOutcome(response(200, { status: 'reauthenticated' })),
    ).toEqual({ kind: 'reauthenticated' })
  })

  it.each([
    ['logged_in', { kind: 'session' }],
    ['registered', { kind: 'session' }],
    ['link_required', { kind: 'link' }],
  ])(
    'prefers the server status %s over the reauth purpose',
    (status, outcome) => {
      expect(toSSOReauthCallbackOutcome(response(200, { status }))).toEqual(
        outcome,
      )
    },
  )

  it('maps an unknown 200 status to failed on the account page', () => {
    expect(
      toSSOReauthCallbackOutcome(response(200, { status: 'other' })),
    ).toEqual({ kind: 'account', reauthError: 'failed' })
  })

  it.each([
    [400, 'SSO_STATE_INVALID', 'expired'],
    [400, 'REAUTH_IDENTITY_MISMATCH', 'identityMismatch'],
    [400, 'REAUTH_STALE', 'stale'],
    [409, 'PASSWORD_SET', 'passwordSet'],
    [400, 'SSO_EMAIL_UNVERIFIED', 'failed'],
    [409, 'SSO_EMAIL_ANOTHER_METHOD', 'failed'],
  ])('maps %i %s to %s on the account page', (status, code, reauthError) => {
    expect(toSSOReauthCallbackOutcome(detail(status, code))).toEqual({
      kind: 'account',
      reauthError,
    })
  })

  it('maps 401 to the login page without a message', () => {
    expect(
      toSSOReauthCallbackOutcome(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      ),
    ).toEqual({ kind: 'login' })
  })

  it.each([
    [502, { code: 'IDP_ERROR', message: 'x' }],
    [500, { code: 'INTERNAL_ERROR', message: 'x' }],
    [400, { code: 'VALIDATION_ERROR', message: 'x', details: [] }],
  ])('maps %i to failed on the account page', (status, data) => {
    expect(toSSOReauthCallbackOutcome(response(status, data))).toEqual({
      kind: 'account',
      reauthError: 'failed',
    })
  })
})

function linkResponse(status: number, data: unknown) {
  return { status, data, headers: new Headers() } as completeSSOLinkResponse
}

describe('toSSOLinkSubmitOutcome', () => {
  const user = {
    id: '00000000-0000-4000-8000-000000000001',
    email: 'a@example.com',
    displayName: 'Alice',
  }

  it('maps 200 to linked with the user', () => {
    expect(toSSOLinkSubmitOutcome(linkResponse(200, user))).toEqual({
      kind: 'linked',
      user,
    })
  })

  it('maps 401 to passwordMismatch', () => {
    expect(
      toSSOLinkSubmitOutcome(
        linkResponse(401, { code: 'UNAUTHORIZED', message: 'x' }),
      ),
    ).toEqual({ kind: 'passwordMismatch' })
  })

  it('maps 410 to expired', () => {
    expect(
      toSSOLinkSubmitOutcome(linkResponse(410, { code: 'GONE', message: 'x' })),
    ).toEqual({ kind: 'expired' })
  })

  it('maps 409 SSO_EMAIL_ANOTHER_METHOD to emailAnotherMethod', () => {
    expect(
      toSSOLinkSubmitOutcome(
        linkResponse(409, {
          code: 'CONFLICT',
          message: 'x',
          details: [{ code: 'SSO_EMAIL_ANOTHER_METHOD' }],
        }),
      ),
    ).toEqual({ kind: 'emailAnotherMethod' })
  })

  it('maps 400 TWO_FACTOR_REQUIRED to twoFactorRequired', () => {
    expect(
      toSSOLinkSubmitOutcome(
        linkResponse(400, {
          code: 'VALIDATION_ERROR',
          message: 'x',
          details: [{ field: 'code', code: 'TWO_FACTOR_REQUIRED' }],
        }),
      ),
    ).toEqual({ kind: 'twoFactorRequired' })
  })

  it.each([
    [409, { code: 'CONFLICT', message: 'x' }],
    [400, { code: 'VALIDATION_ERROR', message: 'x' }],
    [500, { code: 'INTERNAL_ERROR', message: 'x' }],
  ])('maps %i without a known reason to failed', (status, data) => {
    expect(toSSOLinkSubmitOutcome(linkResponse(status, data))).toEqual({
      kind: 'failed',
    })
  })
})
