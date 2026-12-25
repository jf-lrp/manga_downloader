import { describe, expect, it } from 'vitest'
import { detectSite, isSeriesURL } from './site'

describe('detectSite', () => {
  it('recognizes mangafire and comix across domains', () => {
    expect(detectSite('https://comix.li/title/x/1-chapter-1')).toBe('comix')
    expect(detectSite('https://comix.to/title/x/1-chapter-1')).toBe('comix')
    expect(detectSite('https://www.comix.cc/title/x/1-chapter-1')).toBe('comix')
    expect(detectSite('https://mangafire.to/title/x/chapter/1')).toBe('mangafire')
    expect(detectSite('mangafire.cc/title/x/volume/2')).toBe('mangafire')
  })

  it('uses custom knownSites list when supplied', () => {
    expect(detectSite('https://example.org/read/1', ['example'])).toBe('example')
    expect(detectSite('https://notcomix.li/read/1')).toBe('generic')
  })

  it('falls back to generic on unknown or partial URLs', () => {
    expect(detectSite('https://other.test/page')).toBe('generic')
    expect(detectSite('')).toBe('generic')
    expect(detectSite('not a url')).toBe('generic')
  })
})

describe('isSeriesURL', () => {
  it('detects mangafire and comix series URLs', () => {
    expect(isSeriesURL('https://mangafire.to/title/82043-bouryoku-banzai')).toBe(true)
    expect(isSeriesURL('mangafire.to/manga/82043-bouryoku-banzai/')).toBe(true)
    expect(isSeriesURL('https://comix.li/title/2rj2-bouryoku-banzai')).toBe(true)
  })

  it('rejects chapter, volume, and unknown URLs', () => {
    expect(isSeriesURL('https://mangafire.to/title/82043-bouryoku-banzai/chapter/123')).toBe(false)
    expect(isSeriesURL('https://mangafire.to/title/82043-bouryoku-banzai/volume/456')).toBe(false)
    expect(isSeriesURL('https://comix.li/title/2rj2-bouryoku-banzai/11896910-chapter-79')).toBe(false)
    expect(isSeriesURL('https://example.com/title/foo')).toBe(false)
  })
})
