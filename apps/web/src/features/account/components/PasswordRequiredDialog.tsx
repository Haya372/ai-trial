import { Button, DialogFooter, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import { PasswordDialog } from './PasswordFormParts'

interface PasswordRequiredDialogProps {
  open: boolean
  onClose: () => void
  onSetupPassword: () => void
}

export default function PasswordRequiredDialog({
  open,
  onClose,
  onSetupPassword,
}: PasswordRequiredDialogProps) {
  const { t } = useTranslation('account')
  return (
    <PasswordDialog
      open={open}
      title={t('identity.passwordRequired.title')}
      busy={false}
      onClose={onClose}
    >
      <div className="flex flex-col gap-4">
        <Text>{t('identity.passwordRequired.description')}</Text>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('identity.passwordRequired.cancel')}
          </Button>
          <Button type="button" variant="primary" onClick={onSetupPassword}>
            {t('identity.passwordRequired.setup')}
          </Button>
        </DialogFooter>
      </div>
    </PasswordDialog>
  )
}
