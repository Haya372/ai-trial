import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { runEventMutation } from '../runEventMutation'

interface DeleteMutationOptions {
  // Returns true when the caller has shown the error itself (e.g. inside a
  // dialog), which suppresses the default error toast.
  handleError?: (data: unknown) => boolean
}

// Shared by useEventDelete and useSubscriptionDelete: both are a single DELETE
// call keyed by an id, differing only in which id/endpoint/error-message mode
// they use. Kept here so a future fix to the delete flow (loading state,
// error handling, query invalidation) can't be applied to one and missed in
// the other.
export function useDeleteMutation<TArg = void>(
  id: string | null,
  deleteFn: (
    id: string,
    arg: TArg,
  ) => Promise<{ status: number; data: unknown }>,
  mode: 'delete' | 'unsubscribe',
  successMessage: string,
  onDeleted: () => void,
  options: DeleteMutationOptions = {},
) {
  const { t } = useTranslation(['event', 'common'])
  const queryClient = useQueryClient()
  const [isDeleting, setIsDeleting] = useState(false)

  const handleDelete = async (arg: TArg) => {
    if (!id) return
    setIsDeleting(true)
    await runEventMutation({
      queryClient,
      request: deleteFn(id, arg),
      expectedStatus: 204,
      mode,
      successMessage,
      t,
      onSuccess: onDeleted,
      handleError: options.handleError,
    })
    setIsDeleting(false)
  }

  return { handleDelete, isDeleting }
}
