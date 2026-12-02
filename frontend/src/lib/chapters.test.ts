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
})
