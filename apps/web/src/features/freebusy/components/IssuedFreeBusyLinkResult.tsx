import { Alert, AlertDescription, Button, Input, Label, Text } from '@repo/ui'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

interface IssuedFreeBusyLinkResultProps {
  url: string
  onClose: () => void
}

export default function IssuedFreeBusyLinkResult({
  url,
  onClose,
}: IssuedFreeBusyLinkResultProps) {
  const { t } = useTranslation('freebusy')
  const [copied, setCopied] = useState(false)
  const [copyError, setCopyError] = useState(false)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) clearTimeout(timerRef.current)
    }
  }, [])

  async function handleCopy() {
    try {
      await navigator.clipboard.writeText(url)
      setCopyError(false)
      setCopied(true)
      if (timerRef.current !== null) clearTimeout(timerRef.current)
      timerRef.current = setTimeout(() => {
        setCopied(false)
        timerRef.current = null
      }, 2000)
    } catch {
      setCopyError(true)
      setCopied(false)
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-2">
        <Label htmlFor="issued-url">{t('issue.url')}</Label>
        <div className="flex gap-2">
          <Input
            id="issued-url"
            value={url}
            readOnly
            aria-label={t('issue.url')}
            onFocus={(e) => e.currentTarget.select()}
          />
          <Button
            type="button"
            variant="secondary"
            onClick={() => void handleCopy()}
          >
            {copied ? t('issue.copied') : t('issue.copy')}
          </Button>
        </div>
        {copyError && (
          <Alert variant="destructive">
            <AlertDescription>{t('issue.copyError')}</AlertDescription>
          </Alert>
        )}
      </div>
      <Text variant="caption">{t('issue.urlNotice')}</Text>
      <div className="flex justify-end">
        <Button type="button" variant="primary" onClick={onClose}>
          {t('issue.close')}
        </Button>
      </div>
    </div>
  )
}
