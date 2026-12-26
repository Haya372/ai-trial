import { Button, DialogFooter, Text, toast } from '@repo/ui'
import { useTranslation } from 'react-i18next'

interface RecoveryCodesContentProps {
  recoveryCodes: string[]
  onClose: () => void
}

export default function RecoveryCodesContent({
  recoveryCodes,
  onClose,
}: RecoveryCodesContentProps) {
  const { t } = useTranslation('account')

  const copy = async () => {
    try {
      // navigator.clipboard is undefined outside a secure context, which
      // throws here and is reported like a rejected write.
      await navigator.clipboard.writeText(recoveryCodes.join('\n'))
      toast.success(t('twoFactor.recoveryCodes.copySuccess'))
    } catch {
      toast.error(t('twoFactor.recoveryCodes.copyFailure'))
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <Text>{t('twoFactor.recoveryCodes.description')}</Text>
      <ul className="grid grid-cols-2 gap-2 font-mono">
        {recoveryCodes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={() => void copy()}>
          {t('twoFactor.recoveryCodes.copy')}
        </Button>
        <Button type="button" variant="primary" onClick={onClose}>
          {t('twoFactor.recoveryCodes.close')}
        </Button>
      </DialogFooter>
    </div>
  )
}
