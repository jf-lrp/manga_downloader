import { describe, expect, it } from 'vitest'
import { folderTags, type VersionItem } from './versions'

const ch = (url: string, rest: Partial<VersionItem> = {}): VersionItem => ({
  kind: 'chapter',
  number: '1202',
  label: 'Ch. 1202',
  url: `https://mangafire.to/title/x/chapter/${url}`,
  ...rest,
})
const tag = (items: VersionItem[]) => {
  const tags = folderTags(items)
  return items.map((i) => tags[i.url] ?? '')
}

describe('folderTags', () => {
  it('keeps the plain name for a single English or unlabelled version', () => {
    expect(tag([ch('a', { lang: 'en', type: 'official' })])).toEqual([''])
    expect(tag([ch('a')])).toEqual([''])
  })

  it('tags a single version in another language', () => {
    expect(tag([ch('a', { lang: 'ja' })])).toEqual(['JA'])
  })

  it('tells languages and official versions apart', () => {
    expect(
      tag([
        ch('a', { lang: 'en', type: 'unofficial' }),
        ch('b', { lang: 'en', type: 'official' }),
        ch('c', { lang: 'ja', type: 'unofficial' }),
        ch('d', { lang: 'pt-br', type: 'official' }),
      ]),
    ).toEqual(['', 'EN Official', 'JA', 'PT-BR Official'])
  })

  it('uses the group when the site names one', () => {
    expect(
      tag([ch('a', { group: 'VIZ Media', type: 'official' }), ch('b', { group: 'TCB Scans' })]),
    ).toEqual(['VIZ Media', 'TCB Scans'])
  })

  it('adds the link id when versions are otherwise alike', () => {
    expect(tag([ch('abc', { lang: 'en' }), ch('def', { lang: 'en' })])).toEqual(['EN abc', 'EN def'])
    expect(
      tag([ch('11-chapter-1202', { group: 'G' }), ch('12-chapter-1202', { group: 'g' })]),
    ).toEqual(['G 11', 'g 12'])
  })

  it('does not mix up chapters and volumes with the same number', () => {
    expect(tag([ch('a', { lang: 'en' }), ch('b', { lang: 'en', kind: 'volume' })])).toEqual(['', ''])
  })
})
