import {
  Alert,
  AlertDescription,
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
} from '@repo/ui'
import { useTranslation } from 'react-i18next'

interface RevokeFreeBusyLinkDialogProps {
  open: boolean
  isRevoking: boolean
  hasError: boolean
  onConfirm: () => void
  onCancel: () => void
}

export default function RevokeFreeBusyLinkDialog({
  open,
  isRevoking,
  hasError,
  onConfirm,
  onCancel,
}: RevokeFreeBusyLinkDialogProps) {
  const { t } = useTranslation('freebusy')
  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        // Escape still requests a close while revoking; ignore it so the dialog
        // stays tied to the request until it settles.
        if (!next && !isRevoking) onCancel()
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('revoke.title')}</AlertDialogTitle>
          <AlertDialogDescription>
            {t('revoke.description')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {hasError && (
          <Alert variant="destructive">
            <AlertDescription>{t('revoke.error')}</AlertDescription>
          </Alert>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={isRevoking}>
            {t('revoke.cancel')}
          </AlertDialogCancel>
          <Button
            variant="destructive"
            onClick={onConfirm}
            loading={isRevoking}
          >
            {t('revoke.confirm')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
