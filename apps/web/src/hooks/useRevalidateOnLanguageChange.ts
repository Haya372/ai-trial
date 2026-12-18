import { useEffect, useEffectEvent } from 'react'
import type { FieldPath, FieldValues, UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

export function useRevalidateOnLanguageChange<T extends FieldValues>(
  form: UseFormReturn<T>,
): void {
  const { i18n } = useTranslation()

  // Reads the errors through an Effect Event so the effect is keyed on
  // `i18n.language` alone: this re-validates currently-errored fields only
  // when the language changes, so a displayed error message is re-translated
  // instead of staying stuck until the field is next touched. Depending on
  // form.formState.errors would make trigger() re-fire the effect in a loop.
  // The language is passed only to mark what the effect reacts to.
  const revalidateErroredFields = useEffectEvent((_language: string) => {
    const erroredFields = Object.keys(form.formState.errors) as FieldPath<T>[]
    if (erroredFields.length > 0) {
      form.trigger(erroredFields)
    }
  })
  const { language } = i18n
  useEffect(() => {
    revalidateErroredFields(language)
  }, [language])
}
