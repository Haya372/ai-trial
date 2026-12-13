import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useReauthGate } from './useReauthGate'

const until = '2026-12-13T10:10:00Z'
const untilMs = Date.parse(until)

function setup(reauthenticatedUntil: string | undefined, nowMs: number) {
  const onProceed = vi.fn()
  const { result } = renderHook(() =>
    useReauthGate({ reauthenticatedUntil, onProceed, now: () => nowMs }),
  )
  return { result, onProceed }
}

describe('useReauthGate', () => {
  it('本人確認が有効期限内なら、ダイアログを開かずに操作へ進む', () => {
    const { result, onProceed } = setup(until, untilMs - 1)
    act(() => result.current.request('emailChange'))
    expect(onProceed).toHaveBeenCalledWith('emailChange')
    expect(result.current.dialog.operation).toBeNull()
  })

  it('本人確認が有効期限切れなら、本人確認ダイアログを開く', () => {
    const { result, onProceed } = setup(until, untilMs)
    act(() => result.current.request('withdrawal'))
    expect(onProceed).not.toHaveBeenCalled()
    expect(result.current.dialog.operation).toBe('withdrawal')
    expect(result.current.dialog.expired).toBe(false)
  })

  it('本人確認をしていなければ、本人確認ダイアログを開く', () => {
    const { result, onProceed } = setup(undefined, untilMs)
    act(() => result.current.request('passwordSetup'))
    expect(onProceed).not.toHaveBeenCalled()
    expect(result.current.dialog.operation).toBe('passwordSetup')
  })

  it('REAUTH_REQUIREDを受けたら、期限切れの表示で本人確認ダイアログを開く', () => {
    const { result, onProceed } = setup(until, untilMs - 1)
    act(() => result.current.handleReauthRequired('unlinkIdentity'))
    expect(onProceed).not.toHaveBeenCalled()
    expect(result.current.dialog.operation).toBe('unlinkIdentity')
    expect(result.current.dialog.expired).toBe(true)
  })

  it('本人確認に成功したら、ダイアログを閉じて元の操作へ進む', () => {
    const { result, onProceed } = setup(undefined, untilMs)
    act(() => result.current.handleReauthRequired('emailChange'))
    act(() => result.current.dialog.onReauthenticated())
    expect(onProceed).toHaveBeenCalledWith('emailChange')
    expect(result.current.dialog.operation).toBeNull()
  })

  it('キャンセルしたら、ダイアログを閉じて操作へ進まない', () => {
    const { result, onProceed } = setup(undefined, untilMs)
    act(() => result.current.request('emailChange'))
    act(() => result.current.dialog.onCancel())
    expect(onProceed).not.toHaveBeenCalled()
    expect(result.current.dialog.operation).toBeNull()
  })

  it('期限切れの表示で開いた後に通常の操作から開いたら、期限切れの表示を消す', () => {
    const { result } = setup(undefined, untilMs)
    act(() => result.current.handleReauthRequired('emailChange'))
    act(() => result.current.dialog.onCancel())
    act(() => result.current.request('emailChange'))
    expect(result.current.dialog.expired).toBe(false)
  })
})
