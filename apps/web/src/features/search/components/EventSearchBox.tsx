import { Button, Input } from '@repo/ui'
import { type FormEvent, useState } from 'react'
import { useTranslation } from 'react-i18next'

const MAX_KEYWORD_LENGTH = 100

interface EventSearchBoxProps {
  onSearch: (q: string) => void
}

export default function EventSearchBox({ onSearch }: EventSearchBoxProps) {
  const { t } = useTranslation('calendar')
  const [value, setValue] = useState('')
  const keyword = value.trim()

  function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (keyword === '') return
    onSearch(keyword)
  }

  return (
    <form
      role="search"
      onSubmit={handleSubmit}
      className="flex items-center gap-1"
    >
      <div className="w-48">
        <Input
          size="sm"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          maxLength={MAX_KEYWORD_LENGTH}
          placeholder={t('search.placeholder')}
          aria-label={t('search.placeholder')}
        />
      </div>
      <Button
        type="submit"
        variant="secondary"
        size="sm"
        disabled={keyword === ''}
      >
        {t('search.submit')}
      </Button>
    </form>
  )
}
