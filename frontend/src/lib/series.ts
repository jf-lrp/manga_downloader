import type { sites } from '../../wailsjs/go/models'
import { versionKey } from './versions'

export type SeriesItem = sites.SeriesItem
export type ItemType = 'official' | 'unofficial'

// What to pick when a chapter has several versions.
export interface VersionPrefs {
  oneVersion: boolean
  lang: string
  language: string
  type: ItemType
}

export const DEFAULT_PREFS: VersionPrefs = {
  oneVersion: false,
  lang: 'en',
  language: 'English',
  type: 'official',
}

// A series entry with the values sorting and filtering need, worked out once.
export interface Row {
  item: SeriesItem
  url: string
  key: string // shared by all versions of one chapter
  num: number // NaN when the number is not numeric
  text: string // lowercase text the search looks in
}

export interface RowFilter {
  search?: string
  lang?: string
  type?: string
  group?: string
}

export interface LanguageCount {
  lang: string
  language: string
  count: number
}

export function parsePrefs(raw: string | null): VersionPrefs {
  try {
    const p = JSON.parse(raw ?? 'null')
    const known = typeof p?.lang === 'string' && p.lang !== ''
    return {
      oneVersion: p?.oneVersion === true,
      lang: known ? p.lang : DEFAULT_PREFS.lang,
      language: known ? String(p.language || p.lang) : DEFAULT_PREFS.language,
      type: p?.type === 'unofficial' ? 'unofficial' : 'official',
    }
  } catch {
    return { ...DEFAULT_PREFS }
  }
}

export function toRow(item: SeriesItem): Row {
  const number = item.number.trim()
  return {
    item,
    url: item.url,
    key: versionKey(item),
    num: number === '' ? NaN : Number(number),
    text: [item.label, item.number, item.title, item.group].filter(Boolean).join('\n').toLowerCase(),
  }
}

function compareText(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0
}

// Empty values sort last.
function compareOptional(a = '', b = ''): number {
  if (!a || !b) return (a ? 0 : 1) - (b ? 0 : 1)
  return compareText(a, b)
}

// Orders like SortSeriesItems in Go, then keeps the versions of one chapter
// together: preferred language, other languages, official first. The link
// breaks ties, so the order does not depend on when an entry arrived.
export function compareRows(a: Row, b: Row, preferredLang: string): number {
  const aNumeric = !Number.isNaN(a.num)
  const bNumeric = !Number.isNaN(b.num)
  if (aNumeric !== bNumeric) return aNumeric ? -1 : 1
  if (aNumeric && a.num !== b.num) return a.num - b.num
  if (a.key !== b.key) {
    return (aNumeric ? 0 : compareText(a.item.label, b.item.label)) || compareText(a.key, b.key)
  }
  const la = a.item.lang ?? ''
  const lb = b.item.lang ?? ''
  if (la !== lb) {
    if (la === preferredLang) return -1
    if (lb === preferredLang) return 1
    return compareOptional(a.item.language || la, b.item.language || lb) || compareOptional(la, lb)
  }
  const official = Number(b.item.type === 'official') - Number(a.item.type === 'official')
  return official || compareOptional(a.item.group, b.item.group) || compareText(a.url, b.url)
}

export function sortRows(rows: readonly Row[], preferredLang: string): Row[] {
  return [...rows].sort((a, b) => compareRows(a, b, preferredLang))
}

// Adds the items whose link is not listed yet. rows must already be sorted for
// preferredLang; only the new items are sorted, then merged in.
export function mergeItems(
  rows: readonly Row[],
  items: readonly SeriesItem[],
  preferredLang: string,
): readonly Row[] {
  if (!items.length) return rows
  const seen = new Set(rows.map((r) => r.url))
  const fresh: Row[] = []
  for (const item of items) {
    if (seen.has(item.url)) continue
    seen.add(item.url)
    fresh.push(toRow(item))
  }
  if (!fresh.length) return rows
  fresh.sort((a, b) => compareRows(a, b, preferredLang))

  const merged: Row[] = []
  let i = 0
  for (const row of fresh) {
    while (i < rows.length && compareRows(rows[i], row, preferredLang) <= 0) merged.push(rows[i++])
    merged.push(row)
  }
  while (i < rows.length) merged.push(rows[i++])
  return merged
}

export function filterRows(rows: readonly Row[], filter: RowFilter): readonly Row[] {
  const q = (filter.search ?? '').trim().toLowerCase()
  const { lang, type, group } = filter
  if (!q && !lang && !type && !group) return rows
  return rows.filter(
    ({ item, text }) =>
      (!lang || item.lang === lang) &&
      (!type || item.type === type) &&
      (!group || item.group === group) &&
      (!q || text.includes(q)),
  )
}

// Lists the languages found, the preferred one first, then by name.
export function countLanguages(rows: readonly Row[], preferredLang: string): LanguageCount[] {
  const counts = new Map<string, LanguageCount>()
  for (const { item } of rows) {
    if (!item.lang) continue
    const entry = counts.get(item.lang)
    if (entry) entry.count++
    else {
      const language = item.language || item.lang.toUpperCase()
      counts.set(item.lang, { lang: item.lang, language, count: 1 })
    }
  }
  return [...counts.values()].sort(
    (a, b) =>
      Number(b.lang === preferredLang) - Number(a.lang === preferredLang) ||
      a.language.localeCompare(b.language),
  )
}

export function countTypes(rows: readonly Row[]): Record<ItemType, number> {
  const counts = { official: 0, unofficial: 0 }
  for (const { item } of rows) {
    if (item.type === 'official' || item.type === 'unofficial') counts[item.type]++
  }
  return counts
}

export function listGroups(rows: readonly Row[]): string[] {
  const groups = new Set<string>()
  for (const { item } of rows) if (item.group) groups.add(item.group)
  return [...groups].sort((a, b) => a.localeCompare(b))
}

// Picks the version to download from versions of one chapter: the preferred
// language, else any other; within that the preferred type, else the first.
// An entry without a language counts as being in the preferred one.
export function pickOne(versions: readonly Row[], prefs: VersionPrefs): Row | undefined {
  let best: Row | undefined
  let bestScore = -1
  for (const row of versions) {
    const { lang, type } = row.item
    const score = (!lang || lang === prefs.lang ? 2 : 0) + (type === prefs.type ? 1 : 0)
    if (score > bestScore) {
      best = row
      bestScore = score
    }
  }
  return best
}

// Returns the links that selecting candidates in bulk adds to selected. With
// "one version" on, that is one per chapter, and none for a chapter that
// already has a selected version anywhere in all, even a hidden one.
export function bulkPick(
  candidates: readonly Row[],
  all: readonly Row[],
  selected: ReadonlySet<string>,
  prefs: VersionPrefs,
): string[] {
  if (!prefs.oneVersion) {
    return candidates.filter((r) => !selected.has(r.url)).map((r) => r.url)
  }
  const covered = new Set<string>()
  if (selected.size) {
    for (const row of all) if (selected.has(row.url)) covered.add(row.key)
  }
  const chapters = new Map<string, Row[]>()
  for (const row of candidates) {
    if (covered.has(row.key)) continue
    const versions = chapters.get(row.key)
    if (versions) versions.push(row)
    else chapters.set(row.key, [row])
  }
  return [...chapters.values()].map((versions) => pickOne(versions, prefs)!.url)
}

// Returns the rows a shift-click covers, from one index to the other. With
// wholeChapters the ends grow to all versions of their chapter, so the result
// is the same whichever version was clicked.
export function rowsBetween(
  visible: readonly Row[],
  from: number,
  to: number,
  wholeChapters: boolean,
): Row[] {
  let start = Math.min(from, to)
  let end = Math.max(from, to)
  if (wholeChapters) {
    while (start > 0 && visible[start - 1].key === visible[start].key) start--
    while (end < visible.length - 1 && visible[end + 1].key === visible[end].key) end++
  }
  return visible.slice(start, end + 1)
}

// Counts the selected chapters that have no version in the preferred language
// among those selected. Entries without a language are not counted.
export function countOtherLanguage(
  rows: readonly Row[],
  selected: ReadonlySet<string>,
  preferredLang: string,
): number {
  const other = new Map<string, boolean>()
  for (const { url, key, item } of rows) {
    if (!selected.has(url)) continue
    const differs = !!item.lang && item.lang !== preferredLang
    other.set(key, differs && (other.get(key) ?? true))
  }
  let count = 0
  for (const differs of other.values()) if (differs) count++
  return count
}

export function formatCount(n: number): string {
  return n.toLocaleString('en-US')
}

// total is 0 while the site has not said how many entries there are.
export function progressText(loaded: number, total: number): string {
  if (total > loaded) return `Loading… ${formatCount(loaded)} of about ${formatCount(total)}`
  return `Loading… ${formatCount(loaded)} so far`
}

export function selectionText(selected: number, otherLanguage: number, language: string): string {
  const text = `${formatCount(selected)} selected`
  return otherLanguage ? `${text}, ${formatCount(otherLanguage)} not in ${language}` : text
}

// The rows of a fixed-height list to render for the current scroll position,
// as a half-open range.
export function visibleRange(
  scrollTop: number,
  viewport: number,
  rowHeight: number,
  count: number,
  overscan = 8,
): [number, number] {
  const first = Math.max(0, Math.min(Math.floor(scrollTop / rowHeight), count))
  const last = Math.ceil((scrollTop + viewport) / rowHeight)
  return [Math.max(0, first - overscan), Math.max(0, Math.min(last + overscan, count))]
}
