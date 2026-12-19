import { useUrlFragmentToken } from '../../../hooks/useUrlFragmentToken'

export function usePasswordResetToken(): string | null {
  return useUrlFragmentToken()
}
