import { Button, Text } from '@repo/ui'
import { useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

export default function ErrorFallback() {
  const { t } = useTranslation()
  const router = useRouter()

  // reset はエラー境界を戻すだけで beforeLoad・loader を再実行しないため、
  // invalidate でルートを読み込み直す（エラー境界のリセットも含まれる）
  const retry = () => {
    void router.invalidate()
  }

  return (
    <div
      role="alert"
      className="flex h-screen flex-col items-center justify-center gap-4 p-8 text-center"
    >
      <Text variant="h2">{t('errors.unexpectedTitle')}</Text>
      <Text variant="body">{t('errors.unexpectedDescription')}</Text>
      <Button variant="primary" onClick={retry}>
        {t('errors.retry')}
      </Button>
    </div>
  )
}
