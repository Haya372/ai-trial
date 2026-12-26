import type { TFunction } from 'i18next'

export function localDateParts(dateTime: string): {
  year: number
  month: number
  day: number
} {
  const date = new Date(dateTime)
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

export function formatTotpSecret(secret: string): string {
  return secret.match(/.{1,4}/g)?.join(' ') ?? ''
}
