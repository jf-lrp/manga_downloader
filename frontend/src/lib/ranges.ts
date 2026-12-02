export function parseRangeSpec(spec: string): (numStr: string) => boolean {
  const tokens = spec
    .split(/[,\s]+/)
    .map((t) => t.trim())
    .filter(Boolean)

  if (!tokens.length) return () => false

  const ranges: { min: number; max: number }[] = []
  const exacts = new Set<string>()

  for (const tok of tokens) {
    const dash = tok.indexOf('-')
    if (dash > 0 && dash < tok.length - 1) {
      const a = Number(tok.slice(0, dash))
      const b = Number(tok.slice(dash + 1))
      if (Number.isFinite(a) && Number.isFinite(b)) {
        ranges.push({ min: Math.min(a, b), max: Math.max(a, b) })
        continue
      }
    }
    const n = Number(tok)
    if (Number.isFinite(n)) {
      ranges.push({ min: n, max: n })
    } else {
      exacts.add(tok.toLowerCase())
    }
  }

  return (numStr: string) => {
    const trimmed = numStr.trim()
    if (!trimmed) return false
    const n = Number(trimmed)
    if (Number.isFinite(n)) {
      return ranges.some((r) => n >= r.min && n <= r.max)
    }
    return exacts.has(trimmed.toLowerCase())
  }
}
