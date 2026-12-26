import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import type { FreeBusyLinkWithToken } from '../../../api/generated'
import { useIssueFreeBusyLink } from '../hooks/useIssueFreeBusyLink'
import IssueFreeBusyLinkForm from './IssueFreeBusyLinkForm'
import IssuedFreeBusyLinkResult from './IssuedFreeBusyLinkResult'

interface IssueFreeBusyLinkDialogProps {
  open: boolean
  onCancel: () => void
  onIssuedClose: (link: FreeBusyLinkWithToken) => void
  onUnauthorized: () => void
  now?: () => Date
}

export default function IssueFreeBusyLinkDialog({
  open,
  onCancel,
  onIssuedClose,
  onUnauthorized,
  now,
}: IssueFreeBusyLinkDialogProps) {
  const { t } = useTranslation('freebusy')
  const {
    form,
    fieldErrors,
    formError,
    isSubmitting,
    issued,
    onSubmit,
    onExpiresAtEdited,
  } = useIssueFreeBusyLink({ open, onUnauthorized, now })

  function handleOpenChange(next: boolean) {
    if (!next) {
      if (issued) {
        onIssuedClose(issued.link)
      } else if (!isSubmitting) {
        onCancel()
      }
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {issued ? t('issue.issuedTitle') : t('issue.title')}
          </DialogTitle>
        </DialogHeader>

        {issued ? (
          <IssuedFreeBusyLinkResult
            url={issued.fullUrl}
            onClose={() => onIssuedClose(issued.link)}
          />
        ) : (
          <IssueFreeBusyLinkForm
            form={form}
            fieldErrors={fieldErrors}
            formError={formError}
            isSubmitting={isSubmitting}
            onSubmit={onSubmit}
            onCancel={onCancel}
            onExpiresAtEdited={onExpiresAtEdited}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
