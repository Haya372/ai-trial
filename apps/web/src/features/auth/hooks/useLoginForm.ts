import { useMemo } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from '@repo/ui'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import {
  login,
  TwoFactorRequiredLoginResponseStatus,
} from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { useAuthStore } from '../../../stores/auth'
import { createLoginSchema, type LoginFormValues } from '../types'
import { getLoginErrorMessage } from '../utils'

export function useLoginForm(onSuccess?: () => void) {
  const { t } = useTranslation(['auth', 'common'])
  const setUser = useAuthStore((s) => s.setUser)
  const queryClient = useQueryClient()
  const schema = useMemo(() => createLoginSchema(t), [t])
  const form = useForm<LoginFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { email: '', password: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (data: LoginFormValues) => {
    try {
      const res = await login({ email: data.email, password: data.password })
      if (res.status !== 200) {
        toast.error(getLoginErrorMessage(res.data, t))
        return
      }
      // 認証コード入力画面（/login/two-factor）は後続のIssueで追加する。それまではログインできなかったものとして扱う
      if (
        res.data.status ===
        TwoFactorRequiredLoginResponseStatus.two_factor_required
      ) {
        toast.error(t('login.errors.fallback'))
        return
      }
      // 未ログインのときに取得したクエリ（ログイン状態・共有詳細の isSubscribed など）を残さない
      queryClient.clear()
      setUser(res.data)
      toast.success(t('login.toastSuccess'))
      onSuccess?.()
    } catch (error) {
      toast.error(getLoginErrorMessage(error, t))
    }
  }

  return { form, onSubmit }
}
