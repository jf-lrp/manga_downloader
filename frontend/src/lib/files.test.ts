import { describe, expect, it } from 'vitest'
import { fileURL, pageNumber, thumbURL } from './files'

describe('files helpers', () => {
  it('encodes file and thumbnail URLs', () => {
    expect(fileURL('001.jpg')).toBe('/files/001.jpg')
    expect(thumbURL('page #1.png')).toBe('/thumbs/page%20%231.png')
  })

  it('extracts page numbers from numbered filenames', () => {
    expect(pageNumber('003.jpg')).toBe(3)
    expect(pageNumber('1000.webp')).toBe(1000)
    expect(pageNumber('003_old.png')).toBe(3)
    expect(pageNumber('cover.jpg')).toBeNull()
  })
})
