import { Loading } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import { useSSOCallback } from '../hooks/useSSOCallback'
import type { SSOCallbackDestination } from '../sso'

interface SSOCallbackPageProps {
  onDone: (destination: SSOCallbackDestination) => void
}

export default function SSOCallbackPage({ onDone }: SSOCallbackPageProps) {
  const { t } = useTranslation('auth')
  useSSOCallback(onDone)
  return (
    <div className="mt-16">
      <Loading label={t('sso.callbackLoading')} />
    </div>
  )
}
