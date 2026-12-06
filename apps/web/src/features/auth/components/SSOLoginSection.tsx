import { Button, Divider } from '@repo/ui'
import { useTranslation } from 'react-i18next'

interface SSOLoginSectionProps {
  isRedirecting: boolean
  onStart: () => void
}

export function SSOLoginSection({
  isRedirecting,
  onStart,
}: SSOLoginSectionProps) {
  const { t } = useTranslation('auth')
  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center gap-3">
        <div className="flex-1">
          <Divider />
        </div>
        <span className="shrink-0 text-sm text-muted-foreground">
          {t('sso.divider')}
        </span>
        <div className="flex-1">
          <Divider />
        </div>
      </div>
      <Button
        type="button"
        variant="outline"
        disabled={isRedirecting}
        onClick={onStart}
      >
        {isRedirecting ? t('sso.redirecting') : t('sso.button')}
      </Button>
    </div>
  )
}
