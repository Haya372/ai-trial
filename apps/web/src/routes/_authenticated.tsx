import { createFileRoute, Outlet, redirect } from '@tanstack/react-router'
import { getMe } from '../api/generated'
import { useAuthStore } from '../stores/auth'

export const Route = createFileRoute('/_authenticated')({
  beforeLoad: async () => {
    if (useAuthStore.getState().user) {
      return
    }
    // 再読み込み・直接アクセスではストアが空になるため、セッションCookieが
    // 有効かをサーバーに確認してユーザーを復元する（SPEC-001）
    const res = await getMe()
    if (res.status === 200) {
      useAuthStore.getState().setUser(res.data)
      return
    }
    if (res.status === 401) {
      throw redirect({ to: '/login' })
    }
    // 5xx はセッションの有効性を判断できないため、ログイン画面へは送らず
    // エラー画面（再試行）を表示する。通信エラーも getMe の例外として同じ扱いになる
    throw new Error(`auth check failed: ${res.status}`)
  },
  component: () => <Outlet />,
})
