import type { sites } from '../../wailsjs/go/models'

export type VersionItem = Pick<
  sites.SeriesItem,
  'kind' | 'number' | 'label' | 'url' | 'lang' | 'type' | 'group'
>

// The key shared by all versions of one chapter or volume.
export function versionKey(item: VersionItem): string {
  return `${item.kind}:${item.number || item.label.trim().toLowerCase()}`
}

function urlID(url: string): string {
  const last = url.split(/[?#]/)[0].split('/').filter(Boolean).pop() ?? ''
  return /^(\d+)-/.exec(last)?.[1] ?? last
}

function baseTag(item: VersionItem): string {
  const lang = (item.lang ?? '').toUpperCase()
  if (item.group) return lang && lang !== 'EN' ? `${lang} ${item.group}` : item.group
  if (item.type === 'official') return `${lang} Official`.trim()
  return lang === 'EN' ? '' : lang
}

// Maps each URL to the tag that keeps its folder apart from other versions of
// the same chapter, e.g. "JA" or "EN Official". A chapter with a single
// English version gets no entry, so it keeps the plain folder name. Pass the
// whole listing rather than a selection, so tags do not depend on what is
// picked together.
export function folderTags(items: readonly VersionItem[]): Record<string, string> {
  const chapters = new Map<string, VersionItem[]>()
  for (const item of items) {
    const key = versionKey(item)
    const list = chapters.get(key)
    if (list) list.push(item)
    else chapters.set(key, [item])
  }

  const tags: Record<string, string> = {}
  for (const versions of chapters.values()) {
    if (versions.length === 1) {
      const lang = (versions[0].lang ?? '').toUpperCase()
      if (lang && lang !== 'EN') tags[versions[0].url] = lang
      continue
    }
    const counts = new Map<string, number>()
    for (const v of versions) {
      const key = baseTag(v).toLowerCase()
      counts.set(key, (counts.get(key) ?? 0) + 1)
    }
    for (const v of versions) {
      let tag = baseTag(v)
      if ((counts.get(tag.toLowerCase()) ?? 0) > 1) {
        tag = `${tag || (v.lang ?? '').toUpperCase()} ${urlID(v.url)}`.trim()
      }
      if (tag) tags[v.url] = tag
    }
  }
  return tags
}
