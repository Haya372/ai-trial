import { Alert, AlertDescription, Button, DialogFooter, Text } from '@repo/ui'

export interface ConfirmOperationContentProps {
  description: string
  confirmLabel: string
  confirmVariant: 'primary' | 'destructive'
  cancelLabel: string
  errorMessage: string | null
  busy: boolean
  onConfirm: () => void
  onClose: () => void
}

// The body of a dialog that only asks to confirm an operation. The dialog
// itself (PasswordDialog) stays with the caller, so that the body and its hook
// unmount, and drop their error, when the dialog closes.
export default function ConfirmOperationContent({
  description,
  confirmLabel,
  confirmVariant,
  cancelLabel,
  errorMessage,
  busy,
  onConfirm,
  onClose,
}: ConfirmOperationContentProps) {
  return (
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
  )
}
