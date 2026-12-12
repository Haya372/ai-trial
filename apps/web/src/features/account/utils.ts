import type { TFunction } from 'i18next'

export function linkedDateParts(linkedAt: string): {
  year: number
  month: number
  day: number
} {
  const date = new Date(linkedAt)
  return {
    year: date.getFullYear(),
    month: date.getMonth() + 1,
    day: date.getDate(),
  }
}

export function providerLabel(
  provider: string,
  t: TFunction<'account'>,
): string {
  if (provider === 'mock') {
    return t('identity.providers.mock')
  }
  return provider
}
