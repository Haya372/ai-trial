import { useMemo, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { toast } from '@repo/ui'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { requestPasswordReset } from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import {
  createPasswordResetRequestSchema,
  type PasswordResetRequestFormValues,
} from '../types'
import { getPasswordResetRequestErrorMessage } from '../utils'

export function usePasswordResetRequestForm() {
  const { t } = useTranslation(['auth', 'common'])
  const [isSubmitted, setIsSubmitted] = useState(false)
  const schema = useMemo(() => createPasswordResetRequestSchema(t), [t])
  const form = useForm<PasswordResetRequestFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { email: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (data: PasswordResetRequestFormValues) => {
    try {
      const res = await requestPasswordReset({ email: data.email })
      if (res.status !== 202) {
        toast.error(getPasswordResetRequestErrorMessage(res.data, t))
        return
      }
      setIsSubmitted(true)
    } catch (error) {
      toast.error(getPasswordResetRequestErrorMessage(error, t))
    }
  }

  return { form, onSubmit, isSubmitted }
}
