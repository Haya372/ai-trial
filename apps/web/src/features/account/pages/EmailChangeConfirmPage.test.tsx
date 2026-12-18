import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { confirmEmailChange } from '../../../api/generated'
import EmailChangeConfirmPage from './EmailChangeConfirmPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, confirmEmailChange: vi.fn() }
})

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ to, children }: { to: string; children: ReactNode }) => (
      <a href={to}>{children}</a>
    ),
  }
})

const TOKEN = 'email-change-token-abc'
const TITLE = 'メールアドレスの変更'
const DESCRIPTION =
  'メールアドレスの変更を完了するには、「変更を確定する」を押してください。'
const SUBMIT_BUTTON = '変更を確定する'
const SUCCESS_MESSAGE =
  'メールアドレスを変更しました。次回のログインから新しいメールアドレスを使ってください。'
const GONE_MESSAGE =
  'この確認リンクは無効か、有効期限が切れています。アカウント設定からもう一度メールアドレスの変更を申請してください。'
const EMAIL_TAKEN_MESSAGE =
  'このメールアドレスは別のアカウントで使われているため、変更できませんでした。'
const MISSING_TOKEN_MESSAGE =
  '確認リンクを確認できませんでした。メールのリンクをもう一度開いてください。'
const NETWORK_ERROR = '通信に失敗しました。もう一度お試しください。'

function openWithHash(hash: string) {
  window.history.replaceState(null, '', `/email-change${hash}`)
}

function mockResponse(status: number, data?: unknown) {
  vi.mocked(confirmEmailChange).mockResolvedValueOnce({
    data,
    status,
    headers: new Headers(),
  } as never)
}

beforeEach(() => {
  vi.mocked(confirmEmailChange).mockReset()
  openWithHash(`#token=${TOKEN}`)
})

afterEach(() => {
  window.history.replaceState(null, '', '/')
  vi.clearAllMocks()
})

describe('EmailChangeConfirmPage', () => {
  it('見出しと本文とボタンを表示する', () => {
    render(<EmailChangeConfirmPage />)
    expect(screen.getByText(TITLE)).toBeInTheDocument()
    expect(screen.getByText(DESCRIPTION)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: SUBMIT_BUTTON }),
    ).toBeInTheDocument()
  })

  it('表示しただけではAPIを呼ばない', () => {
    render(<EmailChangeConfirmPage />)
    expect(confirmEmailChange).not.toHaveBeenCalled()
  })

  it('URLからhashが消える', async () => {
    expect(window.location.hash).toBe(`#token=${TOKEN}`)
    render(<EmailChangeConfirmPage />)
    await waitFor(() => {
      expect(window.location.hash).toBe('')
    })
    expect(window.location.pathname).toBe('/email-change')
    expect(window.location.href).not.toContain(TOKEN)
  })

  it('ボタン押下でconfirmEmailChange({ token })を呼ぶ', async () => {
    mockResponse(204)
    render(<EmailChangeConfirmPage />)
    fireEvent.click(screen.getByRole('button', { name: SUBMIT_BUTTON }))
    await waitFor(() => {
      expect(confirmEmailChange).toHaveBeenCalledWith({ token: TOKEN })
    })
  })

  it('204で成功文言と「トップへ」リンクを表示し、ボタンが消える', async () => {
    mockResponse(204)
    render(<EmailChangeConfirmPage />)
    fireEvent.click(screen.getByRole('button', { name: SUBMIT_BUTTON }))
    expect(await screen.findByText(SUCCESS_MESSAGE)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'トップへ' })).toHaveAttribute(
      'href',
      '/',
    )
    expect(
      screen.queryByRole('button', { name: SUBMIT_BUTTON }),
    ).not.toBeInTheDocument()
  })

  it('410でgone文言と「トップへ」リンクを表示し、ボタンが消える', async () => {
    mockResponse(410, { code: 'GONE', message: 'gone' })
    render(<EmailChangeConfirmPage />)
    fireEvent.click(screen.getByRole('button', { name: SUBMIT_BUTTON }))
    expect(await screen.findByText(GONE_MESSAGE)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'トップへ' })).toHaveAttribute(
      'href',
      '/',
    )
    expect(
      screen.queryByRole('button', { name: SUBMIT_BUTTON }),
    ).not.toBeInTheDocument()
  })

  it('409 EMAIL_TAKENでemailTaken文言と「トップへ」リンクを表示し、ボタンが消える', async () => {
    mockResponse(409, {
      code: 'CONFLICT',
      message: '',
      details: [{ code: 'EMAIL_TAKEN', message: '' }],
    })
    render(<EmailChangeConfirmPage />)
    fireEvent.click(screen.getByRole('button', { name: SUBMIT_BUTTON }))
    expect(await screen.findByText(EMAIL_TAKEN_MESSAGE)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'トップへ' })).toHaveAttribute(
      'href',
      '/',
    )
    expect(
      screen.queryByRole('button', { name: SUBMIT_BUTTON }),
    ).not.toBeInTheDocument()
  })

  it('500ならボタン上に通信失敗を表示し、ボタンは残り再試行できる', async () => {
    mockResponse(500, { code: 'INTERNAL_ERROR', message: '' })
    render(<EmailChangeConfirmPage />)
    fireEvent.click(screen.getByRole('button', { name: SUBMIT_BUTTON }))
    expect(await screen.findByText(NETWORK_ERROR)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: SUBMIT_BUTTON }),
    ).toBeInTheDocument()
  })

  it('例外ならボタン上に通信失敗を表示し、ボタンは残り再試行できる', async () => {
    vi.mocked(confirmEmailChange).mockRejectedValueOnce(
      new TypeError('Failed to fetch'),
    )
    render(<EmailChangeConfirmPage />)
    fireEvent.click(screen.getByRole('button', { name: SUBMIT_BUTTON }))
    expect(await screen.findByText(NETWORK_ERROR)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: SUBMIT_BUTTON }),
    ).toBeInTheDocument()
  })

  it('hashなし（再読み込み後）はmissingToken文言を表示し、ボタンなし', () => {
    openWithHash('')
    render(<EmailChangeConfirmPage />)
    expect(screen.getByText(MISSING_TOKEN_MESSAGE)).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: SUBMIT_BUTTON }),
    ).not.toBeInTheDocument()
  })

  it('空のtokenもmissingToken扱い', () => {
    openWithHash('#token=')
    render(<EmailChangeConfirmPage />)
    expect(screen.getByText(MISSING_TOKEN_MESSAGE)).toBeInTheDocument()
  })

  it('送信中はボタンがloading状態になり二重送信しない', async () => {
    vi.mocked(confirmEmailChange).mockReturnValueOnce(new Promise(() => {}))
    render(<EmailChangeConfirmPage />)
    fireEvent.click(screen.getByRole('button', { name: SUBMIT_BUTTON }))
    await waitFor(() => {
      const button = screen.getByRole('button', { name: SUBMIT_BUTTON })
      expect(button).toBeDisabled()
      expect(button).toHaveAttribute('aria-busy', 'true')
    })
    // Second click should not call the API again
    fireEvent.click(screen.getByRole('button', { name: SUBMIT_BUTTON }))
    expect(confirmEmailChange).toHaveBeenCalledTimes(1)
  })
})
