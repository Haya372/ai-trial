import {
  Alert,
  AlertDescription,
  Button,
  Checkbox,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectItemText,
  SelectTrigger,
  SelectValue,
  Text,
  Textarea,
} from '@repo/ui'
import { useTranslation } from 'react-i18next'
import type { UseFormReturn } from 'react-hook-form'
import { Controller } from 'react-hook-form'
import { formatMinute } from '../format'
import type { IssueFieldErrors, IssueFormValues } from '../issueForm'

interface IssueFreeBusyLinkFormProps {
  form: UseFormReturn<IssueFormValues>
  fieldErrors: IssueFieldErrors
  formError: 'timezoneUnavailable' | 'validation' | 'server' | null
  isSubmitting: boolean
  onSubmit: () => Promise<void>
  onCancel: () => void
  onExpiresAtEdited: () => void
}

const WEEKDAY_KEYS = [1, 2, 3, 4, 5, 6, 7] as const

// 0, 30, 60, ... 1440 (49 items)
const TIME_OPTIONS = Array.from({ length: 49 }, (_, i) => i * 30)

// Without items, Select shows the raw minute value instead of the label.
const TIME_ITEMS = TIME_OPTIONS.map((m) => ({
  value: String(m),
  label: formatMinute(m),
}))

export default function IssueFreeBusyLinkForm({
  form,
  fieldErrors,
  formError,
  isSubmitting,
  onSubmit,
  onCancel,
  onExpiresAtEdited,
}: IssueFreeBusyLinkFormProps) {
  const { t } = useTranslation('freebusy')
  const { register, control } = form

  const formErrorMessage =
    formError === 'timezoneUnavailable'
      ? t('issue.errors.timezoneUnavailable')
      : formError === 'validation'
        ? t('issue.errors.validation')
        : formError === 'server'
          ? t('issue.errors.server')
          : null

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        void onSubmit()
      }}
      className="flex flex-col gap-4"
    >
      <Text variant="caption">{t('issue.description')}</Text>

      {formErrorMessage && (
        <Alert role="alert" variant="destructive">
          <AlertDescription>{formErrorMessage}</AlertDescription>
        </Alert>
      )}

      {/* recipientNote */}
      <div className="flex flex-col gap-1">
        <Label htmlFor="recipientNote">{t('issue.recipientNote')}</Label>
        <Textarea
          id="recipientNote"
          aria-invalid={!!fieldErrors.recipientNote}
          aria-describedby={
            fieldErrors.recipientNote ? 'error-recipientNote' : undefined
          }
          {...register('recipientNote')}
        />
        {fieldErrors.recipientNote && (
          <Text
            id="error-recipientNote"
            variant="caption"
            className="text-destructive"
          >
            {t(`issue.errors.${fieldErrors.recipientNote}`)}
          </Text>
        )}
      </div>

      {/* Period (startDate / endDate) */}
      <div className="flex flex-col gap-1">
        <Label>{t('issue.period')}</Label>
        <div className="flex items-center gap-2">
          <div className="flex flex-col gap-1">
            <Label htmlFor="startDate" className="sr-only">
              {t('issue.startDate')}
            </Label>
            <Input
              id="startDate"
              type="date"
              aria-label={t('issue.startDate')}
              aria-invalid={!!fieldErrors.startDate}
              aria-describedby={
                fieldErrors.startDate ? 'error-startDate' : undefined
              }
              {...register('startDate')}
            />
          </div>
          <span>〜</span>
          <div className="flex flex-col gap-1">
            <Label htmlFor="endDate" className="sr-only">
              {t('issue.endDate')}
            </Label>
            <Input
              id="endDate"
              type="date"
              aria-label={t('issue.endDate')}
              aria-invalid={!!fieldErrors.endDate}
              aria-describedby={
                fieldErrors.endDate ? 'error-endDate' : undefined
              }
              {...register('endDate')}
            />
          </div>
        </div>
        {fieldErrors.startDate && (
          <Text
            id="error-startDate"
            variant="caption"
            className="text-destructive"
          >
            {t(`issue.errors.${fieldErrors.startDate}`)}
          </Text>
        )}
        {fieldErrors.endDate && (
          <Text
            id="error-endDate"
            variant="caption"
            className="text-destructive"
          >
            {t(`issue.errors.${fieldErrors.endDate}`)}
          </Text>
        )}
        {fieldErrors.period && (
          <Text
            id="error-period"
            variant="caption"
            className="text-destructive"
          >
            {t(`issue.errors.${fieldErrors.period}`)}
          </Text>
        )}
      </div>

      {/* Weekdays */}
      <div className="flex flex-col gap-1">
        <Label>{t('issue.weekdays')}</Label>
        <Controller
          control={control}
          name="weekdays"
          render={({ field }) => (
            <div
              className="flex gap-2"
              role="group"
              aria-label={t('issue.weekdays')}
              aria-invalid={!!fieldErrors.weekdays}
              aria-describedby={
                fieldErrors.weekdays ? 'error-weekdays' : undefined
              }
            >
              {WEEKDAY_KEYS.map((day) => {
                const checked = field.value.includes(day)
                return (
                  <label key={day} className="flex items-center gap-1">
                    <Checkbox
                      checked={checked}
                      onCheckedChange={(ch) => {
                        const next = ch
                          ? [...field.value, day]
                          : field.value.filter((d) => d !== day)
                        field.onChange(next)
                      }}
                    />
                    {t(`weekday.${day}`)}
                  </label>
                )
              })}
            </div>
          )}
        />
        {fieldErrors.weekdays && (
          <Text
            id="error-weekdays"
            variant="caption"
            className="text-destructive"
          >
            {t(`issue.errors.${fieldErrors.weekdays}`)}
          </Text>
        )}
      </div>

      {/* Time window */}
      <div className="flex flex-col gap-1">
        <Label>{t('issue.timeWindow')}</Label>
        <div className="flex items-center gap-2">
          <Controller
            control={control}
            name="startMinute"
            render={({ field }) => (
              <Select
                items={TIME_ITEMS}
                value={String(field.value)}
                onValueChange={(v) => field.onChange(Number(v))}
              >
                <SelectTrigger aria-label={t('issue.startTime')}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {TIME_OPTIONS.map((m) => (
                    <SelectItem key={m} value={String(m)}>
                      <SelectItemText>{formatMinute(m)}</SelectItemText>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
          <span>〜</span>
          <Controller
            control={control}
            name="endMinute"
            render={({ field }) => (
              <Select
                items={TIME_ITEMS}
                value={String(field.value)}
                onValueChange={(v) => field.onChange(Number(v))}
              >
                <SelectTrigger aria-label={t('issue.endTime')}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {TIME_OPTIONS.map((m) => (
                    <SelectItem key={m} value={String(m)}>
                      <SelectItemText>{formatMinute(m)}</SelectItemText>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
        {fieldErrors.timeWindow && (
          <Text
            id="error-timeWindow"
            variant="caption"
            className="text-destructive"
          >
            {t(`issue.errors.${fieldErrors.timeWindow}`)}
          </Text>
        )}
      </div>

      {/* expiresAt */}
      <div className="flex flex-col gap-1">
        <Label htmlFor="expiresAt">{t('issue.expiresAt')}</Label>
        <Input
          id="expiresAt"
          type="datetime-local"
          aria-label={t('issue.expiresAt')}
          aria-invalid={!!fieldErrors.expiresAt}
          aria-describedby={
            fieldErrors.expiresAt ? 'error-expiresAt' : undefined
          }
          {...register('expiresAt', {
            onChange: onExpiresAtEdited,
          })}
        />
        {fieldErrors.expiresAt && (
          <Text
            id="error-expiresAt"
            variant="caption"
            className="text-destructive"
          >
            {t(`issue.errors.${fieldErrors.expiresAt}`)}
          </Text>
        )}
      </div>

      <div className="flex justify-end gap-2">
        <Button
          type="button"
          variant="secondary"
          disabled={isSubmitting}
          onClick={onCancel}
        >
          {t('issue.cancel')}
        </Button>
        <Button
          type="submit"
          variant="primary"
          disabled={isSubmitting}
          loading={isSubmitting}
        >
          {t('issue.submit')}
        </Button>
      </div>
    </form>
  )
}
