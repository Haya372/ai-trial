import { useState } from 'react'
import {
  EmailTakenErrorResponseDetailsItemCode,
  confirmEmailChange,
} from '../../../api/generated'
import { hasDetailCode } from '../../../lib/errorMessage'

export type ConfirmEmailChangeState =
  | 'ready'
  | 'submitting'
  | 'succeeded'
  | 'gone'
  | 'taken'

export function useConfirmEmailChange(token: string | null) {
  const [state, setState] = useState<ConfirmEmailChangeState>('ready')
  const [networkError, setNetworkError] = useState(false)

  const onConfirm = async () => {
    if (state === 'submitting' || token === null) return
    setState('submitting')
    setNetworkError(false)

    let res: Awaited<ReturnType<typeof confirmEmailChange>>
    try {
      res = await confirmEmailChange({ token })
    } catch {
      setState('ready')
      setNetworkError(true)
      return
    }

    switch (res.status) {
      case 204:
        setState('succeeded')
        return
      case 410:
        setState('gone')
        return
      case 409:
        if (
          hasDetailCode(
            res.data,
            EmailTakenErrorResponseDetailsItemCode.EMAIL_TAKEN,
          )
        ) {
          setState('taken')
          return
        }
        break
    }

    setState('ready')
    setNetworkError(true)
  }

  return { state, networkError, onConfirm }
}
