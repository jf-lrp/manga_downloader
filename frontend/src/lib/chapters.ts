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

// Splits "Chapter 1202 [JA]" into the chapter and its version tag. Other names,
// such as "Extras [2020]", are taken whole.
function splitVersion(name: string): { unit: string; tag: string } {
  const m = /^((?:chapter|volume|episode) \d+(?:\.\d+)?) \[(.+)\]$/i.exec(name)
  return { unit: (m?.[1] ?? name).toLowerCase(), tag: (m?.[2] ?? '').toLowerCase() }
}

// Finds the chapters before and after the open one in its series. Versions of
// one chapter count as one step: the same version is preferred, then an
// untagged one, then the first.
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
  const chapters = new Map<string, { tag: string; ref: ChapterRef }[]>()
  for (const ref of siblings) {
    const { unit, tag } = splitVersion(ref.name)
    const versions = chapters.get(unit)
    if (versions) versions.push({ tag, ref })
    else chapters.set(unit, [{ tag, ref }])
  }
  const active = splitVersion(siblings[idx].name)
  const order = [...chapters.values()]
  const pos = [...chapters.keys()].indexOf(active.unit)
  const pick = (versions: { tag: string; ref: ChapterRef }[] | undefined): ChapterRef | null => {
    if (!versions) return null
    const best =
      versions.find((v) => v.tag === active.tag) ?? versions.find((v) => !v.tag) ?? versions[0]
    return best.ref
  }
  return { current: siblings[idx], prev: pick(order[pos - 1]), next: pick(order[pos + 1]) }
}
