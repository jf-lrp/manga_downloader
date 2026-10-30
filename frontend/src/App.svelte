<script lang="ts">
  import { onMount } from 'svelte'
  import { CancelJob, DefaultFolder, ListImages, StartJob } from '../wailsjs/go/main/App'
  import { main } from '../wailsjs/go/models'
  import { EventsOn } from '../wailsjs/runtime/runtime'
  import OutputPicker from './components/OutputPicker.svelte'
  import Reader from './components/Reader.svelte'
  import StatusBar from './components/StatusBar.svelte'
  import UrlList from './components/UrlList.svelte'
  import Viewer from './components/Viewer.svelte'
  import type { JobDone, JobEvent } from './lib/types'

  const FOLDER_KEY = 'outputFolder'
  const SHOW_BROWSER_KEY = 'showBrowser'

  let urls = $state<string[]>([])
  let folder = $state('')
  let showBrowser = $state(false)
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
    } catch {
      // Keep the default.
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
    } catch {
      // Remembering the setting is a convenience only.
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
      await StartJob(urls, new main.JobOptions({ outputDir: folder, types: [], showBrowser }))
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
    <h1>Manga Downloader</h1>
    <UrlList bind:urls disabled={running} />
    <OutputPicker bind:folder disabled={running} />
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

  aside {
    display: flex;
    flex-direction: column;
    gap: 24px;
    min-height: 0;
    padding: 20px;
    background: var(--panel);
    border-right: 1px solid var(--border);
  }

  h1 {
    margin: 0;
    font-size: 16px;
    font-weight: 600;
  }

  aside :global(.urls) {
    flex: 1;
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
