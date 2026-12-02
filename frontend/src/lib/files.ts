// Images in the output folder are served by the Go folderServer.
export function fileURL(name: string, folder?: string): string {
  const base = `/files/${encodeURIComponent(name)}`
  return folder ? `${base}?d=${encodeURIComponent(folder)}` : base
}

// thumbURL is a small cached preview for the grid; the reader uses fileURL.
export function thumbURL(name: string, folder?: string): string {
  const base = `/thumbs/${encodeURIComponent(name)}`
  return folder ? `${base}?d=${encodeURIComponent(folder)}` : base
}

// pageNumber reads the number a saved file name starts with, as in "003.jpg".
export function pageNumber(name: string): number | null {
  const m = /^(\d+)[._]/.exec(name)
  return m ? Number(m[1]) : null
}
