export interface ChapterRef {
  name: string
  path: string
}

function normPath(p: string): string {
  return p.replace(/[\\/]+$/, '').toLowerCase()
}

function parentDir(p: string): string {
  const clean = p.replace(/[\\/]+$/, '')
  const sep = Math.max(clean.lastIndexOf('\\'), clean.lastIndexOf('/'))
  return sep > 0 ? clean.slice(0, sep) : ''
}

function baseName(p: string): string {
  const clean = p.replace(/[\\/]+$/, '')
  const sep = Math.max(clean.lastIndexOf('\\'), clean.lastIndexOf('/'))
  return sep >= 0 ? clean.slice(sep + 1) : clean
}

export function sameSeriesNeighbors(
  activeFolder: string,
  rootFolder: string,
  subfolders: readonly { name: string; path: string }[],
): { current: ChapterRef | null; prev: ChapterRef | null; next: ChapterRef | null } {
  if (!activeFolder || !rootFolder) {
    return { current: null, prev: null, next: null }
  }
  const activeParent = parentDir(activeFolder)
  if (!activeParent || normPath(activeParent) === normPath(rootFolder)) {
    return { current: null, prev: null, next: null }
  }
  const targetParent = normPath(activeParent)
  const siblings: ChapterRef[] = []
  for (const f of subfolders) {
    if (normPath(parentDir(f.path)) === targetParent) {
      siblings.push({ name: baseName(f.path), path: f.path })
    }
  }
  const activeNorm = normPath(activeFolder)
  const idx = siblings.findIndex((s) => normPath(s.path) === activeNorm)
  if (idx < 0) {
    return { current: { name: baseName(activeFolder), path: activeFolder }, prev: null, next: null }
  }
  return {
    current: siblings[idx],
    prev: idx > 0 ? siblings[idx - 1] : null,
    next: idx + 1 < siblings.length ? siblings[idx + 1] : null,
  }
}
