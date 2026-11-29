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
import type { UpdateEventRequestScope } from '../../../api/generated'
import type { EditScopeAvailability } from '../recurrence'

interface EditScopeDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  availability: EditScopeAvailability
  onSelect: (scope: UpdateEventRequestScope) => void
  pendingScope: UpdateEventRequestScope | null
  errorMessage: string | null
}

const scopeOptions: {
  scope: UpdateEventRequestScope
  labelKey: ParseKeys<'event'>
}[] = [
  { scope: 'single', labelKey: 'editScope.single' },
  { scope: 'future', labelKey: 'editScope.future' },
  { scope: 'all', labelKey: 'editScope.all' },
]

export default function EditScopeDialog({
  open,
  onOpenChange,
  availability,
  onSelect,
  pendingScope,
  errorMessage,
}: EditScopeDialogProps) {
  const { t } = useTranslation('event')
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
          <AlertDialogTitle>{t('editScope.title')}</AlertDialogTitle>
          <AlertDialogDescription>
            {t('editScope.description')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {availability.dateChanged && (
          <Alert>
            <AlertDescription>
              {t('editScope.dateChangedNotice')}
            </AlertDescription>
          </Alert>
        )}
        {errorMessage && (
          <Alert role="alert" variant="destructive">
            <AlertDescription>{errorMessage}</AlertDescription>
          </Alert>
        )}
        <div className="flex flex-col gap-2 pt-4">
          {/* Unavailable scopes stay visible but disabled, so the dialog keeps
              its shape and shows what cannot be chosen. */}
          {scopeOptions.map(({ scope, labelKey }) => (
            <Button
              key={scope}
              variant="primary"
              onClick={() => onSelect(scope)}
              loading={pendingScope === scope}
              disabled={isBusy || !availability.scopes.includes(scope)}
            >
              {t(labelKey)}
            </Button>
          ))}
          <AlertDialogCancel disabled={isBusy}>
            {t('editScope.cancel')}
          </AlertDialogCancel>
        </div>
      </AlertDialogContent>
    </AlertDialog>
  )
}
