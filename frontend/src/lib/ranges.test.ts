import { describe, expect, it } from 'vitest'
import { parseRangeSpec } from './ranges'

describe('parseRangeSpec', () => {
  it('matches single numbers and inclusive ranges including decimals', () => {
    const match = parseRangeSpec('1, 3-5, 10.5-12')
    expect(match('1')).toBe(true)
    expect(match('2')).toBe(false)
    expect(match('3')).toBe(true)
    expect(match('4.5')).toBe(true)
    expect(match('5')).toBe(true)
    expect(match('10.5')).toBe(true)
    expect(match('12')).toBe(true)
    expect(match('13')).toBe(false)
  })

  it('handles reversed ranges and whitespace cleanly', () => {
    const match = parseRangeSpec('10-8 2')
    expect(match('9')).toBe(true)
    expect(match('2')).toBe(true)
    expect(match('7')).toBe(false)
  })

  it('returns false on empty spec', () => {
    const match = parseRangeSpec('   ')
    expect(match('1')).toBe(false)
  })
})
