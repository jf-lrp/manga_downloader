import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { getBookmark, saveBookmark } from './bookmarks'

function createStorageMock() {
  const store = new Map<string, string>()
  return {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => {
      store.set(k, v)
    },
    removeItem: (k: string) => {
      store.delete(k)
    },
    clear: () => store.clear(),
  }
}

describe('bookmarks', () => {
  beforeEach(() => {
    Object.defineProperty(globalThis, 'localStorage', {
      value: createStorageMock(),
      configurable: true,
    })
  })

  afterEach(() => {
    delete (globalThis as { localStorage?: unknown }).localStorage
  })

  it('saves and restores bookmarks per folder', () => {
    expect(getBookmark('D:\\Manga\\Ch1')).toBeNull()
    saveBookmark('D:\\Manga\\Ch1', 12, '013.jpg')
    expect(getBookmark('D:\\Manga\\Ch1')).toMatchObject({ index: 12, file: '013.jpg' })
    expect(getBookmark('D:\\Manga\\Ch2')).toBeNull()
  })

  it('caps stored bookmarks at 50 entries', () => {
    const base = 1_700_000_000_000
    for (let i = 0; i < 55; i++) {
      const origNow = Date.now
      Date.now = () => base + i * 1000
      try {
        saveBookmark(`folder-${i}`, i, `${String(i + 1).padStart(3, '0')}.jpg`)
      } finally {
        Date.now = origNow
      }
    }
    expect(getBookmark('folder-0')).toBeNull()
    expect(getBookmark('folder-4')).toBeNull()
    expect(getBookmark('folder-5')).not.toBeNull()
    expect(getBookmark('folder-54')).toMatchObject({ index: 54, file: '055.jpg' })
  })
})
