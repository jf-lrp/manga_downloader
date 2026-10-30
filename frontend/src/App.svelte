<script lang="ts">
  import { onMount } from 'svelte'
  import { DefaultFolder } from '../wailsjs/go/main/App'
  import OutputPicker from './components/OutputPicker.svelte'
  import UrlList from './components/UrlList.svelte'

  const FOLDER_KEY = 'outputFolder'

  let urls = $state<string[]>([])
  let folder = $state('')

  onMount(() => {
    loadFolder()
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
</script>

<div class="app">
  <aside>
    <h1>Manga Downloader</h1>
    <UrlList bind:urls />
    <OutputPicker bind:folder />
  </aside>

  <main>
    <div class="empty">
      <p>Downloaded images will appear here.</p>
    </div>
  </main>
</div>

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

  main {
    min-width: 0;
    min-height: 0;
  }

  .empty {
    display: grid;
    place-items: center;
    height: 100%;
    color: var(--text-muted);
  }
</style>
