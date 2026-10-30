// Images in the output folder are served by the Go folderServer.
export function fileURL(name: string): string {
  return `/files/${encodeURIComponent(name)}`
}

// pageNumber reads the "NNN_" prefix of a saved file name.
export function pageNumber(name: string): number | null {
  const m = /^(\d+)_/.exec(name)
  return m ? Number(m[1]) : null
}
