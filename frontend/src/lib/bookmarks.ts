const BOOKMARKS_KEY = 'readerBookmarks'
const MAX_BOOKMARKS = 50

export interface Bookmark {
  index: number
  file: string
  updatedAt: number
}

function readAll(): Record<string, Bookmark> {
  try {
    const raw = JSON.parse(localStorage.getItem(BOOKMARKS_KEY) ?? '{}')
    return raw && typeof raw === 'object' ? raw : {}
  } catch {
    return {}
  }
}

export function getBookmark(folder: string): Bookmark | null {
  if (!folder) return null
  const b = readAll()[folder]
  return b && typeof b.index === 'number' ? b : null
}

export function saveBookmark(folder: string, index: number, file: string) {
  if (!folder || !file) return
  const all = readAll()
  all[folder] = { index, file, updatedAt: Date.now() }
  const entries = Object.entries(all)
    .sort((a, b) => b[1].updatedAt - a[1].updatedAt)
    .slice(0, MAX_BOOKMARKS)
  try {
    localStorage.setItem(BOOKMARKS_KEY, JSON.stringify(Object.fromEntries(entries)))
  } catch {
    // Remembering reading position is a convenience only.
  }
}
