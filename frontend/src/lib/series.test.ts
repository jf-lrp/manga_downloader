import { describe, expect, it } from 'vitest'
import {
  bulkPick,
  countLanguages,
  countOtherLanguage,
  countTypes,
  DEFAULT_PREFS,
  filterRows,
  formatCount,
  listGroups,
  mergeItems,
  parsePrefs,
  pickOne,
  progressText,
  rowsBetween,
  selectionText,
  sortRows,
  toRow,
  visibleRange,
  type SeriesItem,
  type VersionPrefs,
} from './series'

const NAMES: Record<string, string> = { en: 'English', ja: 'Japanese', fr: 'French', es: 'Spanish' }

// ch('12', 'en', 'official') has the link "12-en-official".
function ch(number: string, lang = '', type = '', rest: Partial<SeriesItem> = {}): SeriesItem {
  return {
    kind: 'chapter',
    number,
    label: `Ch. ${number}`,
    lang: lang || undefined,
    language: NAMES[lang],
    type: type || undefined,
    url: [number, lang, type, rest.group].filter(Boolean).join('-'),
    ...rest,
  }
}
const rowsOf = (items: SeriesItem[], lang = 'en') => mergeItems([], items, lang)
const urls = (rows: readonly { url: string }[]) => rows.map((r) => r.url)
const one: VersionPrefs = { ...DEFAULT_PREFS, oneVersion: true }

describe('ordering', () => {
  it('sorts by number, with entries that have none last', () => {
    const rows = rowsOf([ch('10'), ch('2'), ch('', '', '', { label: 'Oneshot', url: 'o' }), ch('0'), ch('9.5')])
    expect(urls(rows)).toEqual(['0', '2', '9.5', '10', 'o'])
  })

  it('sorts entries without a number by label', () => {
    const extra = (label: string) => ch('', '', '', { label, url: label })
    expect(urls(rowsOf([extra('Prologue'), extra('Extra'), extra('Oneshot')]))).toEqual([
      'Extra',
      'Oneshot',
      'Prologue',
    ])
  })

  it('keeps versions together: preferred language, others by name, official first', () => {
    const items = [
      ch('2', 'en', 'unofficial'),
      ch('1', 'ja', 'unofficial'),
      ch('1', 'fr', 'official'),
      ch('1', 'en', 'unofficial'),
      ch('1', 'ja', 'official'),
      ch('1', 'en', 'official'),
    ]
    expect(urls(rowsOf(items))).toEqual([
      '1-en-official',
      '1-en-unofficial',
      '1-fr-official',
      '1-ja-official',
      '1-ja-unofficial',
      '2-en-unofficial',
    ])
    expect(urls(sortRows(rowsOf(items), 'ja'))[0]).toBe('1-ja-official')
  })

  it('does not let a different label split a language from its place', () => {
    const items = [ch('1', 'fr', '', { label: 'A 1' }), ch('1', 'en', '', { label: 'Z 1' })]
    expect(urls(rowsOf(items))).toEqual(['1-en', '1-fr'])
  })

  it('orders groups by name and unnamed ones last', () => {
    const items = [ch('1'), ch('1', '', '', { group: 'B' }), ch('1', '', '', { group: 'A' })]
    expect(urls(rowsOf(items))).toEqual(['1-A', '1-B', '1'])
  })
})

describe('mergeItems', () => {
  const items = Array.from({ length: 60 }, (_, i) => [
    ch(String(i), 'en', 'unofficial'),
    ch(String(i), 'ja', 'official'),
    ch(String(i), 'en', 'official'),
  ]).flat()

  it('gives the same list whatever order the batches arrive in', () => {
    const all = urls(rowsOf(items))
    let rows = rowsOf([])
    for (let end = items.length; end > 0; end -= 7) {
      rows = mergeItems(rows, items.slice(Math.max(0, end - 7), end), 'en')
    }
    expect(urls(rows)).toEqual(all)
    expect(all).toHaveLength(180)
  })

  it('drops repeats and returns the same list when nothing is new', () => {
    const rows = rowsOf([ch('1'), ch('1'), ch('2')])
    expect(urls(rows)).toEqual(['1', '2'])
    expect(mergeItems(rows, [ch('2')], 'en')).toBe(rows)
    expect(mergeItems(rows, [], 'en')).toBe(rows)
  })
})

describe('filters', () => {
  const rows = rowsOf([
    ch('1', 'en', 'official', { title: 'Romance Dawn' }),
    ch('1', 'ja', 'unofficial'),
    ch('2', 'ja', 'official', { group: 'Alpha Scans' }),
    ch('3'),
  ])

  it('combines search, language, type and group', () => {
    expect(filterRows(rows, {})).toBe(rows)
    expect(urls(filterRows(rows, { search: ' DAWN ' }))).toEqual(['1-en-official'])
    expect(urls(filterRows(rows, { search: 'alpha' }))).toEqual(['2-ja-official-Alpha Scans'])
    expect(filterRows(rows, { lang: 'ja' })).toHaveLength(2)
    expect(urls(filterRows(rows, { lang: 'ja', type: 'unofficial' }))).toEqual(['1-ja-unofficial'])
    expect(filterRows(rows, { group: 'Alpha Scans', lang: 'en' })).toHaveLength(0)
  })

  it('counts languages with the preferred one first', () => {
    expect(countLanguages(rows, 'en')).toEqual([
      { lang: 'en', language: 'English', count: 1 },
      { lang: 'ja', language: 'Japanese', count: 2 },
    ])
    expect(countLanguages(rows, 'ja')[0].lang).toBe('ja')
    expect(countLanguages(rowsOf([ch('1')]), 'en')).toEqual([])
  })

  it('uses the code when a language has no name', () => {
    expect(countLanguages(rowsOf([ch('1', 'pt-br')]), 'en')[0].language).toBe('PT-BR')
  })

  it('counts types and lists groups', () => {
    expect(countTypes(rows)).toEqual({ official: 2, unofficial: 1 })
    expect(listGroups(rows)).toEqual(['Alpha Scans'])
  })
})

describe('pickOne', () => {
  const pick = (items: SeriesItem[], prefs = one) => pickOne(rowsOf(items), prefs)?.url

  it('takes the preferred language and type', () => {
    const items = [ch('1', 'ja', 'official'), ch('1', 'en', 'unofficial'), ch('1', 'en', 'official')]
    expect(pick(items)).toBe('1-en-official')
    expect(pick(items, { ...one, type: 'unofficial' })).toBe('1-en-unofficial')
    expect(pick(items, { ...one, lang: 'ja' })).toBe('1-ja-official')
  })

  it('puts language before type', () => {
    expect(pick([ch('1', 'ja', 'official'), ch('1', 'en', 'unofficial')])).toBe('1-en-unofficial')
  })

  it('falls back to another language, the preferred type first', () => {
    const items = [ch('1', 'fr', 'unofficial'), ch('1', 'ja', 'official')]
    expect(pick(items)).toBe('1-ja-official')
    expect(pick(items, { ...one, type: 'unofficial' })).toBe('1-fr-unofficial')
    expect(pick([ch('1', 'ja', 'unofficial'), ch('1', 'fr', 'unofficial')])).toBe('1-fr-unofficial')
  })

  it('treats a missing language as a match', () => {
    const items = [ch('1', '', 'unofficial', { group: 'A' }), ch('1', '', 'official', { group: 'B' })]
    expect(pick(items)).toBe('1-official-B')
    expect(pick([ch('1', 'ja', 'official'), ch('1', '', 'unofficial')])).toBe('1-unofficial')
  })

  it('returns nothing for no versions', () => {
    expect(pickOne([], one)).toBeUndefined()
  })
})

describe('bulkPick', () => {
  const rows = rowsOf([
    ch('1', 'en', 'official'),
    ch('1', 'ja', 'official'),
    ch('2', 'en', 'unofficial'),
    ch('2', 'en', 'official'),
    ch('3', 'ja', 'official'),
  ])

  it('takes every row when one version is off, minus those selected', () => {
    expect(bulkPick(rows, rows, new Set(), DEFAULT_PREFS)).toEqual(urls(rows))
    expect(bulkPick(rows, rows, new Set(['3-ja-official']), DEFAULT_PREFS)).toHaveLength(4)
  })

  it('takes one version per chapter and falls back', () => {
    expect(bulkPick(rows, rows, new Set(), one)).toEqual(['1-en-official', '2-en-official', '3-ja-official'])
  })

  it('skips a chapter with a selected version, even a hidden one', () => {
    const visible = filterRows(rows, { lang: 'en' })
    expect(bulkPick(visible, rows, new Set(['1-ja-official']), one)).toEqual(['2-en-official'])
  })

  it('only picks from the rows given', () => {
    expect(bulkPick(filterRows(rows, { lang: 'ja' }), rows, new Set(), one)).toEqual([
      '1-ja-official',
      '3-ja-official',
    ])
  })

  it('does not mix up a chapter and a volume with the same number', () => {
    const both = [toRow(ch('1')), toRow({ ...ch('1'), kind: 'volume', url: 'v1' })]
    expect(bulkPick(both, both, new Set(), one)).toEqual(['1', 'v1'])
  })
})

describe('rowsBetween', () => {
  const rows = rowsOf([ch('1', 'en'), ch('1', 'ja'), ch('2', 'en'), ch('3', 'en'), ch('3', 'ja')])

  it('works in both directions', () => {
    expect(urls(rowsBetween(rows, 1, 2, false))).toEqual(['1-ja', '2-en'])
    expect(urls(rowsBetween(rows, 2, 1, false))).toEqual(['1-ja', '2-en'])
  })

  it('grows to whole chapters', () => {
    expect(rowsBetween(rows, 3, 1, true)).toHaveLength(5)
    expect(urls(rowsBetween(rows, 2, 2, true))).toEqual(['2-en'])
  })
})

describe('countOtherLanguage', () => {
  const rows = rowsOf([ch('1', 'en'), ch('1', 'ja'), ch('2', 'ja'), ch('2', 'fr'), ch('3')])

  it('counts chapters, not versions', () => {
    expect(countOtherLanguage(rows, new Set(['2-ja', '2-fr']), 'en')).toBe(1)
  })

  it('leaves out chapters with a preferred or unknown language', () => {
    expect(countOtherLanguage(rows, new Set(urls(rows)), 'en')).toBe(1)
    expect(countOtherLanguage(rows, new Set(['1-ja', '3']), 'en')).toBe(1)
    expect(countOtherLanguage(rows, new Set(), 'en')).toBe(0)
  })
})

describe('text', () => {
  it('groups digits', () => {
    expect(formatCount(7266)).toBe('7,266')
  })

  it('shows progress with and without a total', () => {
    expect(progressText(640, 7266)).toBe('Loading… 640 of about 7,266')
    expect(progressText(640, 0)).toBe('Loading… 640 so far')
    expect(progressText(700, 640)).toBe('Loading… 700 so far')
  })

  it('mentions other languages only when there are some', () => {
    expect(selectionText(20, 1, 'English')).toBe('20 selected, 1 not in English')
    expect(selectionText(1200, 0, 'English')).toBe('1,200 selected')
  })
})

describe('parsePrefs', () => {
  it('falls back to the defaults', () => {
    for (const raw of [null, '', '{', 'null', '3', '{"lang":5,"type":"x","oneVersion":"yes"}']) {
      expect(parsePrefs(raw)).toEqual(DEFAULT_PREFS)
    }
  })

  it('reads back what was saved', () => {
    const prefs: VersionPrefs = { oneVersion: true, lang: 'ja', language: 'Japanese', type: 'unofficial' }
    expect(parsePrefs(JSON.stringify(prefs))).toEqual(prefs)
  })
})

describe('visibleRange', () => {
  it('covers the viewport plus the overscan', () => {
    expect(visibleRange(4000, 400, 40, 7266, 5)).toEqual([95, 115])
  })

  it('stays inside the list', () => {
    expect(visibleRange(0, 400, 40, 3)).toEqual([0, 3])
    expect(visibleRange(99999, 400, 40, 10)).toEqual([2, 10])
    expect(visibleRange(-50, 400, 40, 100, 0)).toEqual([0, 9])
    expect(visibleRange(0, 400, 40, 0)).toEqual([0, 0])
  })
})
