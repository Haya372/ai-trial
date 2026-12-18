import i18next from 'i18next'
import { describe, expect, it } from 'vitest'
import {
  getLoginErrorMessage,
  getPasswordResetErrorMessage,
  getPasswordResetFieldError,
  getPasswordResetRequestErrorMessage,
  getSignupErrorMessage,
  readPasswordResetToken,
} from './utils'

const t = i18next.getFixedT('ja', 'auth')

describe('getLoginErrorMessage', () => {
  it('returns unauthorized message for UNAUTHORIZED error', () => {
    expect(getLoginErrorMessage({ code: 'UNAUTHORIZED' }, t)).toBe(
      'メールアドレスまたはパスワードが正しくありません。SSOで登録した場合は「SSOでログイン」をお使いください。',
    )
  })

  it('returns validation message for VALIDATION_ERROR', () => {
    expect(getLoginErrorMessage({ code: 'VALIDATION_ERROR' }, t)).toBe(
      '入力内容を確認してください',
    )
  })

  it('returns server error message for INTERNAL_ERROR', () => {
    expect(getLoginErrorMessage({ code: 'INTERNAL_ERROR' }, t)).toBe(
      'サーバーエラーが発生しました。しばらく経ってから再試行してください',
    )
  })

  it('returns fallback message for unknown error', () => {
    expect(getLoginErrorMessage(new Error('unknown'), t)).toBe(
      'ログインに失敗しました',
    )
  })
})

describe('getSignupErrorMessage', () => {
  it('returns conflict message for CONFLICT error', () => {
    expect(getSignupErrorMessage({ code: 'CONFLICT' }, t)).toBe(
      'このメールアドレスはすでに使用されています',
    )
  })

  it('returns validation message for VALIDATION_ERROR', () => {
    expect(getSignupErrorMessage({ code: 'VALIDATION_ERROR' }, t)).toBe(
      '入力内容を確認してください',
    )
  })

  it('returns server error message for INTERNAL_ERROR', () => {
    expect(getSignupErrorMessage({ code: 'INTERNAL_ERROR' }, t)).toBe(
      'サーバーエラーが発生しました。しばらく経ってから再試行してください',
    )
  })

  it('returns fallback message for unknown error', () => {
    expect(getSignupErrorMessage(new Error('unknown'), t)).toBe(
      'アカウント登録に失敗しました',
    )
  })
})

describe('getPasswordResetRequestErrorMessage', () => {
  it('returns validation message for VALIDATION_ERROR', () => {
    expect(
      getPasswordResetRequestErrorMessage({ code: 'VALIDATION_ERROR' }, t),
    ).toBe('入力内容を確認してください')
  })

  it('returns server error message for INTERNAL_ERROR', () => {
    expect(
      getPasswordResetRequestErrorMessage({ code: 'INTERNAL_ERROR' }, t),
    ).toBe('サーバーエラーが発生しました。しばらく経ってから再試行してください')
  })

  it('returns fallback message for unknown error', () => {
    expect(getPasswordResetRequestErrorMessage(new Error('unknown'), t)).toBe(
      '送信に失敗しました',
    )
  })
})

describe('readPasswordResetToken', () => {
  it.each([
    { hash: '#token=abc123', expected: 'abc123' },
    { hash: '#token=abc&other=1', expected: 'abc' },
    { hash: '', expected: null },
    { hash: '#', expected: null },
    { hash: '#token=', expected: null },
    { hash: '#other=abc', expected: null },
  ])('returns $expected for hash "$hash"', ({ hash, expected }) => {
    expect(readPasswordResetToken(hash)).toBe(expected)
  })
})

describe('getPasswordResetErrorMessage', () => {
  it('returns validation message for VALIDATION_ERROR', () => {
    expect(getPasswordResetErrorMessage({ code: 'VALIDATION_ERROR' }, t)).toBe(
      '入力内容を確認してください',
    )
  })

  it('returns server error message for INTERNAL_ERROR', () => {
    expect(getPasswordResetErrorMessage({ code: 'INTERNAL_ERROR' }, t)).toBe(
      'サーバーエラーが発生しました。しばらく経ってから再試行してください',
    )
  })

  it('returns fallback message for unknown error', () => {
    expect(getPasswordResetErrorMessage(new Error('unknown'), t)).toBe(
      'パスワードの再設定に失敗しました',
    )
  })
})

describe('getPasswordResetFieldError', () => {
  function validationError(field: string, code: string) {
    return {
      code: 'VALIDATION_ERROR',
      message: 'Validation failed',
      details: [{ field, code, message: 'error' }],
    }
  }

  it.each([
    { code: 'TOO_SHORT', expected: 'パスワードは8文字以上で入力してください' },
    { code: 'TOO_LONG', expected: 'パスワードは72文字以内で入力してください' },
    {
      code: 'INVALID_CHARACTER',
      expected:
        'パスワードには半角の英数字・記号・スペースだけを使ってください',
    },
    {
      code: 'INSUFFICIENT_COMPLEXITY',
      expected:
        '英大文字・英小文字・数字・記号をそれぞれ1文字以上含めてください',
    },
  ])('returns the message for password detail $code', ({ code, expected }) => {
    expect(
      getPasswordResetFieldError(validationError('password', code), t),
    ).toBe(expected)
  })

  it.each([
    {
      name: 'a detail on another field',
      error: validationError('token', 'TOO_SHORT'),
    },
    {
      name: 'an unknown password code',
      error: validationError('password', 'REQUIRED'),
    },
    {
      name: 'no details',
      error: {
        code: 'VALIDATION_ERROR',
        message: 'Validation failed',
        details: [],
      },
    },
    {
      name: 'a non-validation error',
      error: { code: 'INTERNAL_ERROR', message: 'error' },
    },
    { name: 'an exception', error: new Error('unknown') },
  ])('returns null for $name', ({ error }) => {
    expect(getPasswordResetFieldError(error, t)).toBeNull()
  })

  it('reads the details of the given field', () => {
    const error = validationError('newPassword', 'TOO_SHORT')
    expect(getPasswordResetFieldError(error, t, 'newPassword')).toBe(
      'パスワードは8文字以上で入力してください',
    )
    expect(getPasswordResetFieldError(error, t)).toBeNull()
  })
})
