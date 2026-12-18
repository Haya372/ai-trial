import { Alert, AlertDescription, Button, Text } from '@repo/ui'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useUrlFragmentToken } from '../../../hooks/useUrlFragmentToken'
import { useConfirmEmailChange } from '../hooks/useConfirmEmailChange'

const LINK_CLASS = 'text-sm text-primary underline-offset-4 hover:underline'

function BackToTopLink() {
  const { t } = useTranslation('account')
  return (
    <Link to="/" className={LINK_CLASS}>
      {t('email.confirm.backToTop')}
    </Link>
  )
}

export default function EmailChangeConfirmPage() {
  const { t } = useTranslation('account')
  const token = useUrlFragmentToken()
  const { state, networkError, onConfirm } = useConfirmEmailChange(token)

  return (
    <div className="flex flex-col gap-4 max-w-sm mx-auto mt-16">
      <Text variant="h2">{t('email.confirm.title')}</Text>
      {token === null ? (
        <Text>{t('email.confirm.missingToken')}</Text>
      ) : state === 'succeeded' ? (
        <>
          <Text>{t('email.confirm.success')}</Text>
          <BackToTopLink />
        </>
      ) : state === 'gone' ? (
        <>
          <Text>{t('email.confirm.gone')}</Text>
          <BackToTopLink />
        </>
      ) : state === 'taken' ? (
        <>
          <Text>{t('email.confirm.emailTaken')}</Text>
          <BackToTopLink />
        </>
      ) : (
        <>
          <Text>{t('email.confirm.description')}</Text>
          {networkError && (
            <Alert variant="destructive">
              <AlertDescription>{t('email.confirm.network')}</AlertDescription>
            </Alert>
          )}
          <Button
            variant="primary"
            loading={state === 'submitting'}
            onClick={onConfirm}
          >
            {t('email.confirm.submit')}
          </Button>
        </>
      )}
    </div>
  )
}
