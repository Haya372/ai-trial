import {
  Alert,
  AlertDescription,
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
} from '@repo/ui'
import type { ParseKeys } from 'i18next'
import { useTranslation } from 'react-i18next'
import type { DeleteEventScope } from '../../../api/generated'

interface DeleteScopeDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onSelect: (scope: DeleteEventScope) => void
  pendingScope: DeleteEventScope | null
  errorMessage: string | null
}

const scopeOptions: {
  scope: DeleteEventScope
  labelKey: ParseKeys<'calendar'>
}[] = [
  { scope: 'single', labelKey: 'eventDetail.deleteScopeSingle' },
  { scope: 'future', labelKey: 'eventDetail.deleteScopeFuture' },
  { scope: 'all', labelKey: 'eventDetail.deleteScopeAll' },
]

export default function DeleteScopeDialog({
  open,
  onOpenChange,
  onSelect,
  pendingScope,
  errorMessage,
}: DeleteScopeDialogProps) {
  const { t } = useTranslation('calendar')
  const isBusy = pendingScope !== null

  return (
    <AlertDialog
      open={open}
      onOpenChange={(nextOpen) => {
        // Closing mid-request would hide the result (including an error the
        // user must see), so the dialog stays until the request settles.
        if (isBusy) return
        onOpenChange(nextOpen)
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            {t('eventDetail.deleteScopeTitle')}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t('eventDetail.deleteScopeDescription')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {errorMessage && (
          <Alert role="alert" variant="destructive">
            <AlertDescription>{errorMessage}</AlertDescription>
          </Alert>
        )}
        <div className="flex flex-col gap-2 pt-4">
          {scopeOptions.map(({ scope, labelKey }) => (
            <Button
              key={scope}
              variant="destructive"
              onClick={() => onSelect(scope)}
              loading={pendingScope === scope}
              disabled={isBusy}
            >
              {t(labelKey)}
            </Button>
          ))}
          <AlertDialogCancel disabled={isBusy}>
            {t('eventDetail.cancel')}
          </AlertDialogCancel>
        </div>
      </AlertDialogContent>
    </AlertDialog>
  )
}
