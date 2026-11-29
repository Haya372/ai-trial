import {
  Alert,
  AlertDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectItemText,
  SelectTrigger,
  SelectValue,
} from '@repo/ui'
import { type Control, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { RecurrenceEndType } from '../../../api/generated'
import {
  getRepeatOptions,
  RECURRENCE_END_TYPES,
  type RepeatOption,
  repeatOptionLabel,
} from '../recurrence'
import type { EventFormValues } from '../types'

interface RecurrenceFieldsProps {
  control: Control<EventFormValues>
  startAt: Date
  serverError: string | null // 400 from the server about the recurrence as a whole
}

const endTypeLabelKey = {
  indefinite: 'recurrenceForm.endType.indefinite',
  until_date: 'recurrenceForm.endType.untilDate',
  count: 'recurrenceForm.endType.count',
} as const satisfies Record<RecurrenceEndType, string>

export default function RecurrenceFields({
  control,
  startAt,
  serverError,
}: RecurrenceFieldsProps) {
  const { t } = useTranslation('event')
  const [repeat, endType] = useWatch({ control, name: ['repeat', 'endType'] })

  const repeatItems = getRepeatOptions(startAt).map((value) => ({
    value,
    label: repeatOptionLabel(value, startAt, t),
  }))
  const endTypeItems = RECURRENCE_END_TYPES.map((value) => ({
    value,
    label: t(endTypeLabelKey[value]),
  }))

  return (
    <>
      <FormField
        control={control}
        name="repeat"
        render={({ field, fieldState }) => (
          <FormItem>
            <FormLabel>{t('fields.repeat')}</FormLabel>
            <Select
              items={repeatItems}
              value={field.value}
              onValueChange={(value, details) => {
                // When a start date change drops the selected monthly_nth_*
                // option, Select falls back to the first item by itself
                // (reason "none"). useEventForm picks the replacement instead.
                if (details.reason === 'none') return
                field.onChange(value as RepeatOption)
              }}
            >
              <SelectTrigger
                id={field.name}
                aria-invalid={!!fieldState.error}
                onBlur={field.onBlur}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {repeatItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    <SelectItemText>{item.label}</SelectItemText>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <FormMessage />
          </FormItem>
        )}
      />
      {repeat !== 'none' && (
        <FormField
          control={control}
          name="endType"
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('fields.recurrenceEnd')}</FormLabel>
              <Select
                items={endTypeItems}
                value={field.value}
                onValueChange={(value) =>
                  field.onChange(value as RecurrenceEndType)
                }
              >
                <SelectTrigger id={field.name} onBlur={field.onBlur}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {endTypeItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      <SelectItemText>{item.label}</SelectItemText>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormItem>
          )}
        />
      )}
      {repeat !== 'none' && endType === 'until_date' && (
        <FormField
          control={control}
          name="untilDate"
          render={({ field, fieldState }) => (
            <FormItem>
              <FormLabel>{t('fields.untilDate')}</FormLabel>
              <Input
                id={field.name}
                type="date"
                state={fieldState.error ? 'error' : 'default'}
                aria-invalid={!!fieldState.error}
                {...field}
              />
              <FormMessage />
            </FormItem>
          )}
        />
      )}
      {repeat !== 'none' && endType === 'count' && (
        <FormField
          control={control}
          name="count"
          render={({ field, fieldState }) => (
            <FormItem>
              <FormLabel>{t('fields.count')}</FormLabel>
              <div className="flex items-center gap-2">
                <Input
                  id={field.name}
                  type="number"
                  inputMode="numeric"
                  state={fieldState.error ? 'error' : 'default'}
                  aria-invalid={!!fieldState.error}
                  {...field}
                />
                <span className="shrink-0 text-sm">
                  {t('recurrenceForm.countSuffix')}
                </span>
              </div>
              <FormMessage />
            </FormItem>
          )}
        />
      )}
      {repeat !== 'none' && serverError && (
        <Alert variant="destructive">
          <AlertDescription>{serverError}</AlertDescription>
        </Alert>
      )}
    </>
  )
}
