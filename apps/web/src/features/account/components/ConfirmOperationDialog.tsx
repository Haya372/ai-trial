import { Alert, AlertDescription, Button, DialogFooter, Text } from '@repo/ui'
import { PasswordDialog } from './PasswordFormParts'

export interface ConfirmOperationDialogProps {
  open: boolean
  title: string
  description: string
  confirmLabel: string
  confirmVariant: 'primary' | 'destructive'
  cancelLabel: string
  errorMessage: string | null
  busy: boolean
  onConfirm: () => void
  onClose: () => void
}

export default function ConfirmOperationDialog({
  open,
  title,
  description,
  confirmLabel,
  confirmVariant,
  cancelLabel,
  errorMessage,
  busy,
  onConfirm,
  onClose,
}: ConfirmOperationDialogProps) {
  return (
    <PasswordDialog open={open} title={title} busy={busy} onClose={onClose}>
      <div className="flex flex-col gap-4">
        <Text>{description}</Text>
        {errorMessage && (
          <Alert variant="destructive">
            <AlertDescription>{errorMessage}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={onClose}
            disabled={busy}
          >
            {cancelLabel}
          </Button>
          <Button
            type="button"
            variant={confirmVariant}
            onClick={onConfirm}
            loading={busy}
          >
            {confirmLabel}
          </Button>
        </DialogFooter>
      </div>
    </PasswordDialog>
  )
}
