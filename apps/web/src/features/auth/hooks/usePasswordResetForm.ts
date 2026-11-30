import { useMemo, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { toast } from '@repo/ui'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { resetPassword } from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import {
  createPasswordResetSchema,
  type PasswordResetFormValues,
} from '../types'
import {
  getPasswordResetErrorMessage,
  getPasswordResetFieldError,
} from '../utils'

export function usePasswordResetForm(token: string, onSuccess?: () => void) {
  const { t } = useTranslation(['auth', 'common'])
  const [isLinkInvalid, setIsLinkInvalid] = useState(false)
  const schema = useMemo(() => createPasswordResetSchema(t), [t])
  const form = useForm<PasswordResetFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { password: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (data: PasswordResetFormValues) => {
    try {
      const res = await resetPassword({ token, password: data.password })
      if (res.status === 204) {
        toast.success(t('passwordReset.toastSuccess'))
        onSuccess?.()
        return
      }
      if (res.status === 410) {
        setIsLinkInvalid(true)
        return
      }
      const fieldError = getPasswordResetFieldError(res.data, t)
      if (fieldError) {
        form.setError('password', { message: fieldError })
        return
      }
      toast.error(getPasswordResetErrorMessage(res.data, t))
    } catch (error) {
      toast.error(getPasswordResetErrorMessage(error, t))
    }
  }

  return { form, onSubmit, isLinkInvalid }
}
