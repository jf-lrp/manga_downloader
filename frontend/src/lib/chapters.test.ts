import { describe, expect, it } from 'vitest'
import { sameSeriesNeighbors } from './chapters'

describe('sameSeriesNeighbors', () => {
  const root = 'D:\\Manga'
  const subfolders = [
    { name: 'Other Series\\Chapter 1', path: 'D:\\Manga\\Other Series\\Chapter 1' },
    { name: 'Young Maid\\Chapter 1', path: 'D:\\Manga\\Young Maid\\Chapter 1' },
    { name: 'Young Maid\\Chapter 2', path: 'D:\\Manga\\Young Maid\\Chapter 2' },
    { name: 'Young Maid\\Chapter 3', path: 'D:\\Manga\\Young Maid\\Chapter 3' },
    { name: 'One Shot', path: 'D:\\Manga\\One Shot' },
  ]

  it('finds prev and next chapters within the same series only', () => {
    expect(sameSeriesNeighbors('D:\\Manga\\Young Maid\\Chapter 1', root, subfolders)).toEqual({
      current: { name: 'Chapter 1', path: 'D:\\Manga\\Young Maid\\Chapter 1' },
      prev: null,
      next: { name: 'Chapter 2', path: 'D:\\Manga\\Young Maid\\Chapter 2' },
    })

    expect(sameSeriesNeighbors('D:\\Manga\\Young Maid\\Chapter 2', root, subfolders)).toEqual({
      current: { name: 'Chapter 2', path: 'D:\\Manga\\Young Maid\\Chapter 2' },
      prev: { name: 'Chapter 1', path: 'D:\\Manga\\Young Maid\\Chapter 1' },
      next: { name: 'Chapter 3', path: 'D:\\Manga\\Young Maid\\Chapter 3' },
    })

    expect(sameSeriesNeighbors('D:\\Manga\\Young Maid\\Chapter 3', root, subfolders)).toEqual({
      current: { name: 'Chapter 3', path: 'D:\\Manga\\Young Maid\\Chapter 3' },
      prev: { name: 'Chapter 2', path: 'D:\\Manga\\Young Maid\\Chapter 2' },
      next: null,
    })
  })

  it('does not cross-jump between top-level series folders', () => {
    expect(sameSeriesNeighbors('D:\\Manga\\One Shot', root, subfolders)).toEqual({
      current: null,
      prev: null,
      next: null,
    })
  })

  describe('with several versions of a chapter', () => {
    const nav = (names: string[], active: string) => {
      const folders = names.map((n) => ({ name: `One Piece\\${n}`, path: `${root}\\One Piece\\${n}` }))
      const { prev, next } = sameSeriesNeighbors(`${root}\\One Piece\\${active}`, root, folders)
      return [prev?.name ?? null, next?.name ?? null]
    }
    const names = [
      'Chapter 1201 [JA]',
      'Chapter 1202',
      'Chapter 1202 [EN Official]',
      'Chapter 1202 [JA]',
      'Chapter 1203',
      'Chapter 1203 [JA]',
      'Chapter 1204 [EN Official]',
      'Chapter 1204 [TCB Scans]',
    ]

    it('never goes to another version of the same chapter', () => {
      expect(nav(names, 'Chapter 1202')).toEqual(['Chapter 1201 [JA]', 'Chapter 1203'])
      expect(nav(['Chapter 1202', 'Chapter 1202 [JA]'], 'Chapter 1202')).toEqual([null, null])
    })

    it('stays on the same version when the chapter has it', () => {
      expect(nav(names, 'Chapter 1202 [JA]')).toEqual(['Chapter 1201 [JA]', 'Chapter 1203 [JA]'])
      expect(nav(names, 'Chapter 1203 [JA]')[0]).toBe('Chapter 1202 [JA]')
    })

    it('falls back to the untagged version, then to the first', () => {
      expect(nav(names, 'Chapter 1202 [EN Official]')[1]).toBe('Chapter 1203')
      expect(nav(names, 'Chapter 1203 [JA]')[1]).toBe('Chapter 1204 [EN Official]')
      expect(nav(['Chapter 1202', 'Chapter 1202 [JA]', 'Chapter 1203 [JA]'], 'Chapter 1202')[1]).toBe(
        'Chapter 1203 [JA]',
      )
    })

    it('keeps chapters, volumes and other folders apart', () => {
      const mixed = ['Chapter 1', 'Chapter 1 [JA]', 'Chapter 1.5', 'Extras [2020]', 'Extras [2021]', 'Volume 1 [JA]']
      expect(nav(mixed, 'Chapter 1 [JA]')).toEqual([null, 'Chapter 1.5'])
      expect(nav(mixed, 'Extras [2020]')).toEqual(['Chapter 1.5', 'Extras [2021]'])
      expect(nav(mixed, 'Volume 1 [JA]')).toEqual(['Extras [2021]', null])
    })
  })
})
