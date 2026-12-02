import { describe, expect, it } from 'vitest'
import { buildSpreads, spreadIndexForPage } from './spreads'

describe('buildSpreads', () => {
  const files = ['001.jpg', '002.jpg', '003.jpg', '004.jpg', '005.jpg']

  it('keeps page 1 solo when coverOffset is enabled', () => {
    expect(buildSpreads(files, new Set(), true)).toEqual([[0], [1, 2], [3, 4]])
  })

  it('pairs from page 1 when coverOffset is disabled', () => {
    expect(buildSpreads(files, new Set(), false)).toEqual([[0, 1], [2, 3], [4]])
  })

  it('shows wide pages solo without squishing neighbors', () => {
    expect(buildSpreads(files, new Set(['003.jpg']), true)).toEqual([[0], [1], [2], [3, 4]])
    expect(buildSpreads(files, new Set(['002.jpg']), true)).toEqual([[0], [1], [2, 3], [4]])
  })

  it('maps a page index back to its containing spread', () => {
    const spreads = buildSpreads(files, new Set(), true)
    expect(spreadIndexForPage(spreads, 0)).toBe(0)
    expect(spreadIndexForPage(spreads, 2)).toBe(1)
    expect(spreadIndexForPage(spreads, 4)).toBe(2)
    expect(spreadIndexForPage(spreads, 99)).toBe(0)
  })
})
