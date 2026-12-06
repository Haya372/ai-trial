import { describe, expect, it } from 'vitest'
import type { completeSSOAuthorizationResponse } from '../../api/generated'
import { readSSOCallbackParams, toSSOCallbackOutcome } from './sso'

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
