<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { CancelJob, DefaultFolder, ListFolders, ListImages, StartJob } from '../wailsjs/go/main/App'
  import { main } from '../wailsjs/go/models'
  import { EventsOn, WindowSetDarkTheme, WindowSetLightTheme } from '../wailsjs/runtime/runtime'
  import Filters, { type FilterValues } from './components/Filters.svelte'
  import OutputPicker from './components/OutputPicker.svelte'
  import Reader from './components/Reader.svelte'
  import SeriesModal from './components/SeriesModal.svelte'
  import SettingsModal from './components/SettingsModal.svelte'
  import StatusBar from './components/StatusBar.svelte'
  import UrlList from './components/UrlList.svelte'
  import Viewer from './components/Viewer.svelte'
  import { getBookmark } from './lib/bookmarks'
  import { sameSeriesNeighbors } from './lib/chapters'
  import type { FolderMode, JobDone, JobEvent, RowStatus } from './lib/types'

  const URLS_KEY = 'urlQueue'
  const TAGS_KEY = 'urlTags'
  const FOLDER_KEY = 'outputFolder'
  const FOLDER_MODE_KEY = 'folderMode'
  const CONVERT_WEBP_KEY = 'convertWebP'
  const SHOW_BROWSER_KEY = 'showBrowser'
  const FILTERS_KEY = 'filters'
  const THEME_KEY = 'theme'

  let urls = $state<string[]>([])
  // Version tags of queued links, by linkKey.
  let tags = $state<Record<string, string>>({})
  let folder = $state('')
  let activeFolder = $state('')
  let subfolders = $state<main.FolderEntry[]>([])
  let folderMode = $state<FolderMode>('series')
  let convertWebP = $state(false)
  let showBrowser = $state(false)
  let theme = $state<'dark' | 'light'>('dark')
  let filters = $state<FilterValues>({ minKB: 0, minWidth: 0, minHeight: 0, types: [] })
  let running = $state(false)
  let cancelling = $state(false)
  let last = $state<JobEvent | null>(null)
  let done = $state<JobDone | null>(null)
  let error = $state('')
  let files = $state<string[]>([])
  let rowStatuses = $state<Record<number, RowStatus>>({})
  let readerStart = $state<number | null>(null)
  let bookmarkVersion = $state(0)
  let showSettings = $state(false)
  let seriesModalURL = $state<string | null>(null)
  let lastUrlsSig = ''

  onMount(() => {
    loadFolder()
    try {
      const savedTags = JSON.parse(localStorage.getItem(TAGS_KEY) ?? 'null') ?? {}
      tags = Object.fromEntries(
        Object.entries(savedTags).filter((e): e is [string, string] => typeof e[1] === 'string'),
      )
    } catch {
      // Without tags, versions are still kept apart by their link.
    }
    try {
      const savedUrls = JSON.parse(localStorage.getItem(URLS_KEY) ?? 'null')
      if (Array.isArray(savedUrls)) {
        urls = savedUrls.filter((u): u is string => typeof u === 'string' && u.trim() !== '')
        lastUrlsSig = JSON.stringify(urls)
      }
      const savedMode = localStorage.getItem(FOLDER_MODE_KEY)
      if (savedMode === 'nested' || savedMode === 'series' || savedMode === 'none') {
        folderMode = savedMode
      }
      convertWebP = localStorage.getItem(CONVERT_WEBP_KEY) === 'true'
      showBrowser = localStorage.getItem(SHOW_BROWSER_KEY) === 'true'
      if (localStorage.getItem(THEME_KEY) === 'light') theme = 'light'
      const saved = JSON.parse(localStorage.getItem(FILTERS_KEY) ?? 'null')
      if (saved) filters = { ...filters, ...saved }
    } catch {
      // Keep the defaults.
    }
    const offEvent = EventsOn('job:event', (ev: JobEvent) => {
      last = ev
      updateRowStatus(ev)
      if (ev.dir && ev.dir !== activeFolder) {
        activeFolder = ev.dir
        files = []
      }
      if (ev.kind === 'saved' && ev.file && (!ev.dir || ev.dir === activeFolder)) {
        files = [...files, ev.file]
      }
      if (ev.kind === 'converted' && ev.file && (!ev.dir || ev.dir === activeFolder)) {
        files = files.map((f) => (f === ev.previous ? ev.file! : f))
      }
    })
    const offDone = EventsOn('job:done', (d: JobDone) => {
      done = d
      running = cancelling = false
      finalizeRowStatuses(d)
      refresh()
    })
    return () => {
      offEvent()
      offDone()
    }
  })

  function updateRowStatus(ev: JobEvent) {
    const idx = ev.link - 1
    if (idx < 0) return
    const prev = rowStatuses[idx] ?? { state: 'pending', done: 0, total: 0, saved: 0 }
    if (ev.kind === 'discovering') {
      rowStatuses = {
        ...rowStatuses,
        [idx]: { ...prev, state: 'reading', done: ev.done, total: ev.total },
      }
    } else if (ev.kind === 'saved' || ev.kind === 'skipped' || ev.kind === 'failed') {
      rowStatuses = {
        ...rowStatuses,
        [idx]: {
          ...prev,
          state: 'downloading',
          done: ev.done,
          total: ev.total,
          saved: ev.kind === 'saved' ? prev.saved + 1 : prev.saved,
        },
      }
    }
  }

  function normalizeURLKey(raw: string): string {
    const s = raw.trim()
    return s.includes('://') ? s : 'https://' + s
  }

  // The backend may re-encode a link, and a retry queues the link as the
  // backend sent it back, so tags are not kept by the link as typed.
  function linkKey(raw: string): string {
    const s = normalizeURLKey(raw)
    try {
      return new URL(s).href
    } catch {
      return s
    }
  }

  function queuedVersions(): Record<string, string> {
    const versions: Record<string, string> = {}
    for (const u of urls) {
      const tag = tags[linkKey(u)]
      if (tag) versions[u] = tag
    }
    return versions
  }

  function finalizeRowStatuses(d: JobDone) {
    const failedSet = new Set(d.result?.failedPages ?? [])
    if (!d.cancelled && !d.error) {
      const remainingUrls: string[] = []
      const remainingStatuses: Record<number, RowStatus> = {}
      urls.forEach((u) => {
        const norm = normalizeURLKey(u)
        if (!failedSet.has(u) && !failedSet.has(norm)) return
        const idx = remainingUrls.length
        const prob = d.result?.failed?.find((p) => p.url === u || p.url === norm)
        remainingUrls.push(u)
        remainingStatuses[idx] = { state: 'failed', done: 0, total: 0, saved: 0, error: prob?.reason }
      })
      urls = remainingUrls
      lastUrlsSig = JSON.stringify(urls)
      rowStatuses = remainingStatuses
      return
    }
    const next: Record<number, RowStatus> = {}
    urls.forEach((u, i) => {
      const cur = rowStatuses[i]
      const norm = normalizeURLKey(u)
      if (failedSet.has(u) || failedSet.has(norm)) {
        const prob = d.result?.failed?.find((p) => p.url === u || p.url === norm)
        next[i] = { state: 'failed', done: 0, total: 0, saved: 0, error: prob?.reason }
      } else if (cur && cur.state !== 'pending') {
        next[i] = { ...cur, state: 'done' }
      }
    })
    rowStatuses = next
  }

  async function loadFolder() {
    try {
      folder = localStorage.getItem(FOLDER_KEY) ?? ''
    } catch {
      // Storage unavailable; fall back to the default below.
    }
    if (!folder) folder = await DefaultFolder()
  }

  $effect(() => {
    const sig = JSON.stringify(urls)
    if (!running && sig !== lastUrlsSig) {
      lastUrlsSig = sig
      untrack(() => {
        rowStatuses = {}
      })
    }
    try {
      localStorage.setItem(URLS_KEY, sig)
    } catch {
      // Remembering the queue is a convenience only.
    }
  })

  // Forget the tags of links that left the queue, but not of failed ones that
  // can still be retried.
  $effect(() => {
    const keep = new Set([...urls, ...(done?.result?.failedPages ?? [])].map(linkKey))
    const all = Object.entries(tags)
    const kept = all.filter(([key]) => keep.has(key))
    if (kept.length !== all.length) tags = Object.fromEntries(kept)
    try {
      localStorage.setItem(TAGS_KEY, JSON.stringify(Object.fromEntries(kept)))
    } catch {
      // Remembering the tags is a convenience only.
    }
  })

  $effect(() => {
    try {
      if (folder) localStorage.setItem(FOLDER_KEY, folder)
    } catch {
      // Remembering the folder is a convenience only.
    }
  })

  $effect(() => {
    try {
      localStorage.setItem(FOLDER_MODE_KEY, folderMode)
      localStorage.setItem(CONVERT_WEBP_KEY, String(convertWebP))
      localStorage.setItem(SHOW_BROWSER_KEY, String(showBrowser))
      localStorage.setItem(FILTERS_KEY, JSON.stringify(filters))
    } catch {
      // Remembering settings is a convenience only.
    }
  })

  $effect(() => {
    document.documentElement.dataset.theme = theme
    // The Windows title bar follows the system theme unless told otherwise.
    if (theme === 'light') WindowSetLightTheme()
    else WindowSetDarkTheme()
    try {
      localStorage.setItem(THEME_KEY, theme)
    } catch {
      // Remembering the theme is a convenience only.
    }
  })

  // Reload the viewer when the root folder changes, after typing pauses.
  $effect(() => {
    if (!folder) return
    const currentRoot = folder
    const timer = setTimeout(() => {
      activeFolder = currentRoot
      refresh()
    }, 300)
    return () => clearTimeout(timer)
  })

  async function refresh() {
    if (!folder) return
    const target = activeFolder || folder
    try {
      const [listedFiles, listedFolders] = await Promise.all([
        ListImages(target),
        ListFolders(folder),
      ])
      files = listedFiles
      subfolders = listedFolders
    } catch {
      files = []
      subfolders = []
    }
  }

  async function selectFolder(path: string) {
    activeFolder = path
    await refresh()
  }

  async function start() {
    if (running) return
    running = true
    error = ''
    done = null
    last = null
    activeFolder = folder
    const initial: Record<number, RowStatus> = {}
    urls.forEach((_, i) => {
      initial[i] = { state: 'pending', done: 0, total: 0, saved: 0 }
    })
    rowStatuses = initial
    try {
      await refresh()
      await StartJob(
        urls,
        new main.JobOptions({
          outputDir: folder,
          ...filters,
          showBrowser,
          folderMode,
          convertWebP,
          packCBZ: false,
          versions: queuedVersions(),
        }),
      )
    } catch (e) {
      running = false
      rowStatuses = {}
      error = String(e)
    }
  }

  function cancel() {
    cancelling = true
    CancelJob()
  }

  function retryFailed(pages: string[]) {
    urls = [...pages]
    lastUrlsSig = JSON.stringify(urls)
    start()
  }

  function clearCompleted() {
    urls = urls.filter((_, i) => rowStatuses[i]?.state !== 'done')
    lastUrlsSig = JSON.stringify(urls)
    rowStatuses = {}
  }

  function addSeriesItems(picked: string[], pickedTags: Record<string, string> = {}) {
    const sourceURL = seriesModalURL
    seriesModalURL = null
    if (!picked.length) return
    const filtered = sourceURL ? urls.filter((u) => u !== sourceURL) : urls
    const existing = new Set(filtered)
    const added = picked.filter((u) => {
      if (existing.has(u)) return false
      existing.add(u)
      return true
    })
    urls = [...filtered, ...added]
    // Links that were already queued take their new tag too.
    const nextTags = { ...tags }
    for (const u of picked) {
      if (pickedTags[u]) nextTags[linkKey(u)] = pickedTags[u]
      else delete nextTags[linkKey(u)]
    }
    tags = nextTags
  }

  const chapterNav = $derived(sameSeriesNeighbors(activeFolder || folder, folder, subfolders))

  async function switchReaderChapter(path: string) {
    let listedFiles: string[] = []
    let listedFolders: main.FolderEntry[] = []
    try {
      ;[listedFiles, listedFolders] = await Promise.all([
        ListImages(path),
        ListFolders(folder),
      ])
    } catch {
      listedFiles = []
      listedFolders = []
    }
    readerStart = 0
    activeFolder = path
    files = listedFiles
    subfolders = listedFolders
  }

  const bookmarkIndex = $derived.by(() => {
    void bookmarkVersion
    if (!activeFolder || !files.length) return null
    const bm = getBookmark(activeFolder)
    if (!bm) return null
    const byName = files.indexOf(bm.file)
    if (byName >= 0) return byName
    if (bm.index >= 0 && bm.index < files.length) return bm.index
    return null
  })
</script>

<div class="app">
  <aside>
    <header>
      <h1>Manga Downloader</h1>
      <div class="header-icons">
        <button
          class="ghost icon"
          aria-label="Settings"
          title="Settings"
          disabled={running}
          onclick={() => (showSettings = true)}
        >
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <circle cx="12" cy="12" r="3" />
            <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.09a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.09a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
          </svg>
        </button>
        <button
          class="ghost icon"
          aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
          title={theme === 'dark' ? 'Light theme' : 'Dark theme'}
          onclick={() => (theme = theme === 'dark' ? 'light' : 'dark')}
        >
          {#if theme === 'dark'}
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
              <circle cx="12" cy="12" r="4" />
              <path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
            </svg>
          {:else}
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z" />
            </svg>
          {/if}
        </button>
      </div>
    </header>
    <UrlList
      bind:urls
      disabled={running}
      statuses={rowStatuses}
      onclearcompleted={clearCompleted}
      onseries={(u) => (seriesModalURL = u)}
    />
    <OutputPicker bind:folder disabled={running} />
    <div class="field-group">
      <span class="label">Folders</span>
      <div class="seg" role="group" aria-label="Folder organization">
        <button class:on={folderMode === 'nested'} disabled={running} onclick={() => (folderMode = 'nested')} title="Save into \Series\Chapter X\ or \Series\Volume X\. Other versions of a chapter get their own folder, such as \Series\Chapter X [JA]\">
          \Series\Part\
        </button>
        <button class:on={folderMode === 'series'} disabled={running} onclick={() => (folderMode = 'series')} title="Save all pages into \Series\, whatever their language or version">
          \Series\
        </button>
        <button class:on={folderMode === 'none'} disabled={running} onclick={() => (folderMode = 'none')} title="Save directly into the chosen folder">
          Current folder
        </button>
      </div>
    </div>
    <Filters bind:filters disabled={running} />
    <div class="checks">
      <label class="check" title="Re-encode saved pages as WebP (85% quality) to reduce disk usage.">
        <input type="checkbox" bind:checked={convertWebP} disabled={running} />
        Convert to WebP to save space
      </label>
      <label class="check" title="Some sites ask you to confirm you are human. Show the window to do that by hand; it is remembered afterwards.">
        <input type="checkbox" bind:checked={showBrowser} disabled={running} />
        Show browser window
      </label>
    </div>
    <div class="actions">
      {#if running}
        <button class="wide" onclick={cancel} disabled={cancelling}>{cancelling ? 'Cancelling…' : 'Cancel'}</button>
      {:else}
        <button class="primary wide" onclick={start} disabled={!urls.length || !folder}>
          Download {urls.length || ''} {urls.length === 1 ? 'page' : 'pages'}
        </button>
      {/if}
    </div>
  </aside>

  <main>
    <Viewer
      folder={activeFolder || folder}
      rootFolder={folder}
      {subfolders}
      {files}
      live={running}
      bookmarkPage={bookmarkIndex !== null ? bookmarkIndex + 1 : null}
      onselectfolder={selectFolder}
      onresume={() => bookmarkIndex !== null && (readerStart = bookmarkIndex)}
      onrefresh={refresh}
      onopen={(i) => (readerStart = i)}
    />
  </main>

  <div class="status">
    <StatusBar {running} {last} {done} {error} onretry={retryFailed} />
  </div>
</div>

{#if readerStart !== null && files.length}
  <Reader
    {files}
    folder={activeFolder || folder}
    chapterName={chapterNav.current?.name ?? ''}
    prevChapter={chapterNav.prev}
    nextChapter={chapterNav.next}
    onchapter={switchReaderChapter}
    start={Math.min(readerStart, files.length - 1)}
    onclose={() => {
      readerStart = null
      bookmarkVersion++
    }}
  />
{/if}

{#if showSettings}
  <SettingsModal onclose={() => (showSettings = false)} />
{/if}

{#if seriesModalURL}
  <SeriesModal
    seriesURL={seriesModalURL}
    {showBrowser}
    onadd={addSeriesItems}
    onclose={() => (seriesModalURL = null)}
  />
{/if}

<style>
  .app {
    display: grid;
    grid-template-columns: 400px 1fr;
    grid-template-rows: 1fr auto;
    height: 100%;
  }

  /* Scrolls when filters and the details panel leave too little height. */
  aside {
    display: flex;
    flex-direction: column;
    gap: 24px;
    min-height: 0;
    overflow-y: auto;
    padding: 20px;
    background: var(--panel);
    border-right: 1px solid var(--border);
  }

  aside header {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .header-icons {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  aside header .icon {
    color: var(--text-muted);
  }

  h1 {
    margin: 0;
    font-size: 16px;
    font-weight: 600;
  }

  /* The page list fills the free height and scrolls inside it, but keeps
     room for a few rows. */
  aside :global(.urls) {
    flex: 1 1 0;
    min-height: 160px;
  }

  .field-group {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .seg {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 4px;
    padding: 3px;
    background: var(--raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
  }

  .seg button {
    height: 28px;
    padding: 0 6px;
    font-size: 12px;
    background: transparent;
    border: none;
    border-radius: 4px;
    color: var(--text-muted);
  }

  .seg button.on {
    background: var(--hover);
    color: var(--text);
    font-weight: 600;
  }

  .checks {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .check {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--text-muted);
    cursor: pointer;
  }

  .check input {
    width: 16px;
    height: 16px;
    margin: 0;
    accent-color: var(--accent);
  }

  .actions {
    display: flex;
  }

  .wide {
    flex: 1;
    height: 42px;
  }

  main {
    min-width: 0;
    min-height: 0;
  }

  .status {
    grid-column: 1 / -1;
  }
</style>
