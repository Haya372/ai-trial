import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ErrorFallback from './ErrorFallback'

// 再試行の前に recover() を呼ぶと、以後は失敗しなくなる
function renderFailingRoute(failure: 'beforeLoad' | 'component') {
  let failing = true
  const fail = () => {
    if (failing) {
      throw new Error('boom')
    }
  }
  const rootRoute = createRootRoute()
  const route = createRoute({
    getParentRoute: () => rootRoute,
    path: '/',
    beforeLoad: failure === 'beforeLoad' ? fail : undefined,
    component: () => {
      if (failure === 'component') {
        fail()
      }
      return <p>表示できた</p>
    },
  })
  const router = createRouter({
    routeTree: rootRoute.addChildren([route]),
    defaultErrorComponent: ErrorFallback,
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(<RouterProvider router={router} />)
  return {
    recover: () => {
      failing = false
    },
  }
}

describe('ErrorFallback', () => {
  beforeEach(() => {
    // jsdom は scrollTo を実装していないため、スクロール復元の警告を抑える
    vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  })

  it('予期しないエラー発生時のフォールバックUIを表示する', async () => {
    renderFailingRoute('component')
    expect(
      await screen.findByText('予期しないエラーが発生しました'),
    ).toBeInTheDocument()
  })

  it('再試行すると、描画で失敗した画面を表示し直す', async () => {
    const { recover } = renderFailingRoute('component')
    await screen.findByRole('alert')
    recover()
    fireEvent.click(await screen.findByRole('button', { name: '再試行' }))
    expect(await screen.findByText('表示できた')).toBeInTheDocument()
  })

  it('再試行すると、beforeLoad で失敗したルートを読み込み直す', async () => {
    const { recover } = renderFailingRoute('beforeLoad')
    await screen.findByRole('alert')
    recover()
    fireEvent.click(await screen.findByRole('button', { name: '再試行' }))
    expect(await screen.findByText('表示できた')).toBeInTheDocument()
  })

  it('console.error を呼ばない', async () => {
    const consoleErrorSpy = vi
      .spyOn(console, 'error')
      .mockImplementation(() => {})
    // エラーを起こすと React 自身がログを出すため、ErrorFallback を直接描画する
    const rootRoute = createRootRoute({ component: () => <ErrorFallback /> })
    const router = createRouter({
      routeTree: rootRoute,
      history: createMemoryHistory({ initialEntries: ['/'] }),
    })
    render(<RouterProvider router={router} />)
    await screen.findByRole('alert')
    expect(consoleErrorSpy).not.toHaveBeenCalled()
    consoleErrorSpy.mockRestore()
  })
})
