import { describe, expect, it } from 'vitest'
import { formatTimeShort } from './format'

describe('formatTimeShort', () => {
  it('formats a timestamp as month/day hour:minute', () => {
    const value = new Date(2026, 10, 30, 9, 5).toISOString()
    expect(formatTimeShort(value)).toBe('11/30 09:05')
  })

  it('keeps unparseable input and handles empty values', () => {
    expect(formatTimeShort('not-a-date')).toBe('not-a-date')
    expect(formatTimeShort(null)).toBe('-')
  })
})
