import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  RecurringIcon,
  TagBadge,
} from '@repo/ui'
import type { TFunction } from 'i18next'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { EventResponse } from '../../../api/generated'
import { formatTime } from '../../../lib/dateFormat'
import { useEventDelete } from '../../event/hooks/useEventDelete'
import {
  formatRecurrenceSummary,
  isRecurringEvent,
} from '../../event/recurrence'
import { useSubscriptionDelete } from '../hooks/useSubscriptionDelete'
import DeleteScopeDialog from './DeleteScopeDialog'
import LabeledField from './LabeledField'

interface EventDetailModalProps {
  open: boolean
  event: EventResponse | null
  onClose: () => void
  onEdit: (event: EventResponse) => void
  onShare: (event: EventResponse) => void
  onShowDay?: (event: EventResponse) => void
}

function formatDateTime(t: TFunction<'calendar'>, iso: string): string {
  const date = new Date(iso)
  const year = date.getFullYear()
  const month = date.getMonth() + 1
  const day = date.getDate()
  const time = formatTime(date)
  return t('eventDetail.dateTimeFormat', { year, month, day, time })
}

export default function EventDetailModal({
  open,
  event,
  onClose,
  onEdit,
  onShare,
  onShowDay,
}: EventDetailModalProps) {
  const { t } = useTranslation('calendar')
  const { t: tEvent } = useTranslation('event')
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [scopeDialogOpen, setScopeDialogOpen] = useState(false)
  const {
    handleDelete,
    isDeleting,
    handleScopedDelete,
    pendingScope,
    scopeError,
    clearScopeError,
  } = useEventDelete(event, () => {
    setConfirmOpen(false)
    setScopeDialogOpen(false)
    onClose()
  })
  const { handleDelete: handleRemove, isDeleting: isRemoving } =
    useSubscriptionDelete(event?.subscriptionId ?? null, () => {
      setConfirmOpen(false)
      onClose()
    })

  if (!event) return null

  const isBusy = event.isSubscribed ? isRemoving : isDeleting
  const confirmAction = event.isSubscribed ? handleRemove : handleDelete
  const isRecurring = isRecurringEvent(event)

  const showDayButton = onShowDay && (
    <Button variant="secondary" onClick={() => onShowDay(event)}>
      {t('eventDetail.showDay')}
    </Button>
  )

  const openDeleteDialog = () => {
    if (isRecurring) {
      clearScopeError()
      setScopeDialogOpen(true)
    } else {
      setConfirmOpen(true)
    }
  }

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(isOpen) => {
          if (!isOpen) onClose()
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{event.title}</DialogTitle>
            {event.isSubscribed && (
              <span className="text-muted-foreground text-xs">
                {t('eventDetail.subscribedBadge')}
              </span>
            )}
          </DialogHeader>
          <div className="flex flex-col gap-2 text-sm">
            <LabeledField label={t('eventDetail.startLabel')}>
              {formatDateTime(t, event.startAt)}
            </LabeledField>
            <LabeledField label={t('eventDetail.endLabel')}>
              {formatDateTime(t, event.endAt)}
            </LabeledField>
            {isRecurring && (
              <LabeledField label={t('eventDetail.recurrenceLabel')}>
                <span className="inline-flex items-center gap-1 align-middle">
                  <RecurringIcon />
                  {formatRecurrenceSummary(
                    tEvent,
                    event.recurringSeries,
                    event.startAt,
                  )}
                </span>
              </LabeledField>
            )}
            {event.description && (
              <LabeledField label={t('eventDetail.noteLabel')}>
                {event.description}
              </LabeledField>
            )}
            {event.location && (
              <LabeledField label={t('eventDetail.locationLabel')}>
                {event.location}
              </LabeledField>
            )}
            {event.url && (
              <LabeledField label={t('eventDetail.urlLabel')}>
                <a
                  href={event.url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-primary underline"
                >
                  {event.url}
                </a>
              </LabeledField>
            )}
            {event.tags.length > 0 && (
              <LabeledField label={t('eventDetail.tagsLabel')}>
                <span className="inline-flex flex-wrap gap-1 align-middle">
                  {event.tags.map((tag) => (
                    <TagBadge
                      key={tag.id}
                      name={tag.name}
                      color={tag.color}
                      size="sm"
                    />
                  ))}
                </span>
              </LabeledField>
            )}
          </div>
          {event.isSubscribed ? (
            <DialogFooter>
              <Button
                variant="destructive"
                onClick={() => setConfirmOpen(true)}
              >
                {t('eventDetail.removeFromCalendar')}
              </Button>
              {showDayButton}
            </DialogFooter>
          ) : (
            <DialogFooter>
              <Button variant="destructive" onClick={openDeleteDialog}>
                {t('eventDetail.delete')}
              </Button>
              <Button variant="secondary" onClick={() => onEdit(event)}>
                {t('eventDetail.edit')}
              </Button>
              <Button variant="secondary" onClick={() => onShare(event)}>
                {t('eventDetail.share')}
              </Button>
              {showDayButton}
            </DialogFooter>
          )}
        </DialogContent>
      </Dialog>

      <AlertDialog open={confirmOpen} onOpenChange={setConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {event.isSubscribed
                ? t('eventDetail.confirmRemoveTitle')
                : t('eventDetail.confirmDeleteTitle')}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {event.isSubscribed
                ? t('eventDetail.confirmRemoveDescription')
                : t('eventDetail.confirmDeleteDescription')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={isBusy}>
              {t('eventDetail.cancel')}
            </AlertDialogCancel>
            <Button
              variant="destructive"
              onClick={() => confirmAction()}
              loading={isBusy}
            >
              {t(
                event.isSubscribed
                  ? 'eventDetail.removeFromCalendar'
                  : 'eventDetail.delete',
              )}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <DeleteScopeDialog
        open={scopeDialogOpen}
        onOpenChange={setScopeDialogOpen}
        onSelect={handleScopedDelete}
        pendingScope={pendingScope}
        errorMessage={scopeError}
      />
    </>
  )
}
