export type Site = 'comix' | 'mangafire' | 'generic'

// Matches a host label rather than the full domain, so a new TLD such as
// comix.cc still counts. Keep in step with the Go site registry.
export function detectSite(rawURL: string): Site {
  const withScheme = rawURL.includes('://') ? rawURL : `https://${rawURL}`
  try {
    const labels = new URL(withScheme).hostname.toLowerCase().split('.')
    if (labels.includes('comix')) return 'comix'
    if (labels.includes('mangafire')) return 'mangafire'
  } catch {
    // Not a full URL yet; the backend validates before starting.
  }
  return 'generic'
}
