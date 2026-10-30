<script lang="ts">
  import { onMount } from 'svelte'
  import { CancelJob, DefaultFolder, ListImages, StartJob } from '../wailsjs/go/main/App'
  import { main } from '../wailsjs/go/models'
  import { EventsOn, WindowSetDarkTheme, WindowSetLightTheme } from '../wailsjs/runtime/runtime'
  import Filters, { type FilterValues } from './components/Filters.svelte'
  import OutputPicker from './components/OutputPicker.svelte'
  import Reader from './components/Reader.svelte'
  import StatusBar from './components/StatusBar.svelte'
  import UrlList from './components/UrlList.svelte'
  import Viewer from './components/Viewer.svelte'
  import type { JobDone, JobEvent } from './lib/types'

  const FOLDER_KEY = 'outputFolder'
  const SHOW_BROWSER_KEY = 'showBrowser'
  const FILTERS_KEY = 'filters'
  const THEME_KEY = 'theme'

  let urls = $state<string[]>([])
  let folder = $state('')
  let showBrowser = $state(false)
  let theme = $state<'dark' | 'light'>('dark')
  let filters = $state<FilterValues>({ minKB: 0, minWidth: 0, minHeight: 0, types: [] })
  let running = $state(false)
  let cancelling = $state(false)
  let last = $state<JobEvent | null>(null)
  let done = $state<JobDone | null>(null)
  let error = $state('')
  let files = $state<string[]>([])
  let readerStart = $state<number | null>(null)

  onMount(() => {
    loadFolder()
    try {
      showBrowser = localStorage.getItem(SHOW_BROWSER_KEY) === 'true'
      if (localStorage.getItem(THEME_KEY) === 'light') theme = 'light'
      const saved = JSON.parse(localStorage.getItem(FILTERS_KEY) ?? 'null')
      if (saved) filters = { ...filters, ...saved }
    } catch {
      // Keep the defaults.
    }
    const offEvent = EventsOn('job:event', (ev: JobEvent) => {
      last = ev
      if (ev.kind === 'saved' && ev.file) files = [...files, ev.file]
      if (ev.kind === 'converted' && ev.file) files = files.map((f) => (f === ev.previous ? ev.file! : f))
    })
    const offDone = EventsOn('job:done', (d: JobDone) => {
      done = d
      running = cancelling = false
      refresh()
    })
    return () => {
      offEvent()
      offDone()
    }
  })

  async function loadFolder() {
    try {
      folder = localStorage.getItem(FOLDER_KEY) ?? ''
    } catch {
      // Storage unavailable; fall back to the default below.
    }
    if (!folder) folder = await DefaultFolder()
  }

  $effect(() => {
    try {
      if (folder) localStorage.setItem(FOLDER_KEY, folder)
    } catch {
      // Remembering the folder is a convenience only.
    }
  })

  $effect(() => {
    try {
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

  // Reload the viewer when the folder changes, after typing pauses.
  $effect(() => {
    if (!folder) return
    const timer = setTimeout(refresh, 300)
    return () => clearTimeout(timer)
  })

  async function refresh() {
    try {
      files = await ListImages(folder)
    } catch {
      files = []
    }
  }

  async function start() {
    error = ''
    done = null
    last = null
    try {
      await StartJob(urls, new main.JobOptions({ outputDir: folder, ...filters, showBrowser }))
      running = true
    } catch (e) {
      error = String(e)
    }
  }

  function cancel() {
    cancelling = true
    CancelJob()
  }
</script>

<div class="app">
  <aside>
    <header>
      <h1>Manga Downloader</h1>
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
    </header>
    <UrlList bind:urls disabled={running} />
    <OutputPicker bind:folder disabled={running} />
    <Filters bind:filters disabled={running} />
    <label class="check" title="Some sites ask you to confirm you are human. Show the window to do that by hand; it is remembered afterwards.">
      <input type="checkbox" bind:checked={showBrowser} disabled={running} />
      Show browser window
    </label>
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
    <Viewer {files} live={running} onrefresh={refresh} onopen={(i) => (readerStart = i)} />
  </main>

  <div class="status">
    <StatusBar {running} {last} {done} {error} />
  </div>
</div>

{#if readerStart !== null && files.length}
  <Reader {files} start={Math.min(readerStart, files.length - 1)} onclose={() => (readerStart = null)} />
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

  .check {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: -12px;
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
