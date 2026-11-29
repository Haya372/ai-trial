import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { DeleteEventScope, EventResponse } from '../../../api/generated'
import { deleteEvent } from '../../../api/generated'
import { getEventErrorMessage } from '../utils'
import { useDeleteMutation } from './useDeleteMutation'

export function useEventDelete(
  event: EventResponse | null,
  onDeleted: () => void,
) {
  const { t } = useTranslation(['event', 'common'])
  const id = event?.id ?? null
  const successMessage = t('toast.deleteSuccess')

  const { handleDelete, isDeleting } = useDeleteMutation(
    id,
    (eventId) => deleteEvent(eventId),
    'delete',
    successMessage,
    onDeleted,
  )

  // SPEC-009: errors for a recurring event's delete are shown inside the
  // scope dialog, which stays open, rather than as a toast.
  const [scopeError, setScopeError] = useState<string | null>(null)
  const [pendingScope, setPendingScope] = useState<DeleteEventScope | null>(
    null,
  )
  const { handleDelete: deleteWithScope } = useDeleteMutation<DeleteEventScope>(
    id,
    (eventId, scope) => deleteEvent(eventId, { scope }),
    'delete',
    successMessage,
    onDeleted,
    {
      handleError: (data) => {
        setScopeError(getEventErrorMessage(data, 'delete', t))
        return true
      },
    },
  )

  const handleScopedDelete = async (scope: DeleteEventScope) => {
    setScopeError(null)
    setPendingScope(scope)
    await deleteWithScope(scope)
    setPendingScope(null)
  }

  return {
    handleDelete,
    isDeleting,
    handleScopedDelete,
    pendingScope,
    scopeError,
    clearScopeError: () => setScopeError(null),
  }
}
