export type Spread = [number] | [number, number]

export function buildSpreads(
  files: readonly string[],
  wide: ReadonlySet<string>,
  coverOffset: boolean,
): Spread[] {
  const out: Spread[] = []
  let i = 0
  while (i < files.length) {
    if (i === 0 && coverOffset) {
      out.push([0])
      i += 1
      continue
    }
    if (wide.has(files[i])) {
      out.push([i])
      i += 1
      continue
    }
    if (i + 1 < files.length && !wide.has(files[i + 1])) {
      out.push([i, i + 1])
      i += 2
      continue
    }
    out.push([i])
    i += 1
  }
  return out
}

export function spreadIndexForPage(spreads: readonly Spread[], pageIndex: number): number {
  for (let s = 0; s < spreads.length; s++) {
    if (spreads[s].includes(pageIndex)) return s
  }
  return 0
}
