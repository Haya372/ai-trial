import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { SSOLoginSection } from './SSOLoginSection'

describe('SSOLoginSection', () => {
  it('区切り線を、残りの幅を分け合う要素で包む', () => {
    // Divider は shrink-0 w-full で描画されるため、flexの行に直接置くと縮まずにはみ出す
    const { container } = render(
      <SSOLoginSection isRedirecting={false} onStart={() => {}} />,
    )
    const dividers = container.querySelectorAll('[data-slot="divider"]')
    expect(dividers).toHaveLength(2)
    for (const divider of dividers) {
      expect(divider.parentElement).toHaveClass('flex-1')
    }
  })
})
