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

export function useLoginForm(options?: {
  onSuccess?: () => void
  onTwoFactorRequired?: () => void
}) {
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
      if (
        res.data.status ===
        TwoFactorRequiredLoginResponseStatus.two_factor_required
      ) {
        options?.onTwoFactorRequired?.()
        return
      }
      // Drop queries fetched while logged out (login state, shared detail
      // isSubscribed, etc.) to prevent stale data showing after login.
      queryClient.clear()
      setUser(res.data)
      toast.success(t('login.toastSuccess'))
      options?.onSuccess?.()
    } catch (error) {
      toast.error(getLoginErrorMessage(error, t))
    }
  }

  return { form, onSubmit }
}
