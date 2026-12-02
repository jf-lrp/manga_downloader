export type Site = string

const DEFAULT_SITES: readonly string[] = ['comix', 'mangafire']

// Matches a host label rather than the full domain, so a new TLD such as
// comix.cc still counts. Known site names come from the Go site registry.
export function detectSite(rawURL: string, knownSites: readonly string[] = DEFAULT_SITES): Site {
  const withScheme = rawURL.includes('://') ? rawURL : `https://${rawURL}`
  try {
    const labels = new URL(withScheme).hostname.toLowerCase().split('.')
    for (const site of knownSites) {
      if (labels.includes(site.toLowerCase())) return site
    }
  } catch {
    // Not a full URL yet; the backend validates before starting.
  }
  return 'generic'
}

export function isSeriesURL(rawURL: string): boolean {
  const trimmed = rawURL.trim()
  if (!trimmed) return false
  const withScheme = trimmed.includes('://') ? trimmed : `https://${trimmed}`
  try {
    const u = new URL(withScheme)
    const site = detectSite(withScheme, DEFAULT_SITES)
    const segs = u.pathname.split('/').filter(Boolean)
    if (site === 'mangafire') {
      return segs.length === 2 && (segs[0] === 'title' || segs[0] === 'manga')
    }
    if (site === 'comix') {
      return segs.length === 2 && segs[0] === 'title'
    }
  } catch {
    return false
  }
  return false
}
