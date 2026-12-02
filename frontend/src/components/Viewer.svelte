<script lang="ts">
  import { untrack } from 'svelte'
  import { DeleteImages, ExportCBZ, OpenFolder, RenumberImages } from '../../wailsjs/go/main/App'
  import type { main } from '../../wailsjs/go/models'
  import { pageNumber, thumbURL } from '../lib/files'

  let {
    folder,
    rootFolder,
    subfolders = [],
    files,
    live = false,
    bookmarkPage = null,
    onselectfolder,
    onresume,
    onrefresh,
    onopen,
  }: {
    folder: string
    rootFolder: string
    subfolders?: main.FolderEntry[]
    files: string[]
    live?: boolean
    bookmarkPage?: number | null
    onselectfolder?: (path: string) => void
    onresume?: () => void
    onrefresh: () => void
    onopen?: (index: number) => void
  } = $props()

  let grid = $state<HTMLElement>()
  let selecting = $state(false)
  let selected = $state<Set<string>>(new Set())
  let lastClicked = $state<number | null>(null)
  let busy = $state(false)
  let notice = $state('')
  let noticeTimer: ReturnType<typeof setTimeout> | undefined
  // During a download, follow new images while the grid is at the bottom.
  let following = true

  function flash(msg: string) {
    notice = msg
    clearTimeout(noticeTimer)
    noticeTimer = setTimeout(() => (notice = ''), 4000)
  }

  function onScroll() {
    if (!grid) return
    following = grid.scrollHeight - grid.scrollTop - grid.clientHeight < 40
  }

  $effect(() => {
    files.length
    if (live && following && grid) grid.scrollTo({ top: grid.scrollHeight })
  })

  $effect(() => {
    if (live) {
      selecting = false
      selected = new Set()
      lastClicked = null
    }
  })

  $effect(() => {
    folder
    untrack(() => {
      selecting = false
      selected = new Set()
      lastClicked = null
    })
  })

  function toggleSelecting() {
    selecting = !selecting
    selected = new Set()
    lastClicked = null
  }

  function onTileClick(i: number, name: string, e: MouseEvent) {
    if (!selecting) {
      onopen?.(i)
      return
    }
    const next = new Set(selected)
    if (e.shiftKey && lastClicked !== null) {
      const from = Math.min(lastClicked, i)
      const to = Math.max(lastClicked, i)
      for (let k = from; k <= to; k++) {
        next.add(files[k])
      }
    } else if (next.has(name)) {
      next.delete(name)
    } else {
      next.add(name)
    }
    selected = next
    lastClicked = i
  }

  function selectAll() {
    if (selected.size === files.length) {
      selected = new Set()
    } else {
      selected = new Set(files)
    }
  }

  async function removeSelected(renumber: boolean) {
    if (!selected.size || busy) return
    const count = selected.size
    const msg = renumber
      ? `Delete ${count} selected image${count === 1 ? '' : 's'} and renumber the rest?`
      : `Delete ${count} selected image${count === 1 ? '' : 's'}?`
    if (!confirm(msg)) return

    busy = true
    try {
      await DeleteImages(folder, [...selected])
      if (renumber) await RenumberImages(folder)
      selected = new Set()
      selecting = false
      lastClicked = null
      onrefresh()
    } catch (e) {
      flash(String(e))
    } finally {
      busy = false
    }
  }

  async function exportCBZ() {
    if (!files.length || busy) return
    busy = true
    try {
      const saved = await ExportCBZ(folder)
      if (saved) {
        const base = saved.split(/[\\/]/).pop() ?? saved
        flash(`Saved ${base}`)
      }
    } catch (e) {
      flash(String(e))
    } finally {
      busy = false
    }
  }

  async function openInExplorer() {
    try {
      await OpenFolder(folder)
    } catch (e) {
      flash(String(e))
    }
  }

  const showFolderPicker = $derived(subfolders.length > 0 || (folder !== rootFolder && folder !== ''))
  const folderInList = $derived(folder === rootFolder || subfolders.some((s) => s.path === folder))
</script>

<section class="viewer">
  <header>
    <span class="label">Images</span>
    <span class="count">{files.length}</span>

    {#if showFolderPicker && onselectfolder}
      <select
        class="folder-select"
        aria-label="Current folder"
        value={folder}
        onchange={(e) => onselectfolder(e.currentTarget.value)}
      >
        <option value={rootFolder}>Root</option>
        {#if !folderInList && folder}
          <option value={folder}>{folder.slice(rootFolder.length).replace(/^[\\/]+/, '') || folder}</option>
        {/if}
        {#each subfolders as sub (sub.path)}
          <option value={sub.path}>{sub.name} ({sub.count})</option>
        {/each}
      </select>
    {/if}

    {#if notice}
      <span class="notice" title={notice}>{notice}</span>
    {/if}

    <div class="tools">
      {#if bookmarkPage && bookmarkPage > 1 && !selecting && files.length}
        <button class="ghost tool resume" onclick={onresume}>Resume p. {bookmarkPage}</button>
      {/if}
      {#if files.length && !live}
        <button class="ghost tool" class:active={selecting} onclick={toggleSelecting} disabled={busy}>
          {selecting ? 'Done' : 'Select'}
        </button>
        <button class="ghost tool" onclick={exportCBZ} disabled={busy} title="Pack this folder into a .cbz archive">
          Export CBZ…
        </button>
      {/if}
      {#if folder}
        <button class="ghost tool" onclick={openInExplorer} title="Open folder in Explorer">Open folder</button>
      {/if}
      <button class="ghost tool" onclick={onrefresh}>Refresh</button>
    </div>
  </header>

  {#if selecting}
    <div class="select-bar">
      <span>{selected.size} selected</span>
      <button class="ghost tool" onclick={selectAll} disabled={busy}>
        {selected.size === files.length ? 'Select none' : 'Select all'}
      </button>
      <div class="select-actions">
        <button class="tool danger" onclick={() => removeSelected(false)} disabled={!selected.size || busy}>
          Delete ({selected.size})
        </button>
        <button class="tool danger" onclick={() => removeSelected(true)} disabled={!selected.size || busy}>
          Delete &amp; renumber
        </button>
      </div>
    </div>
  {/if}

  {#if files.length}
    <div class="grid" bind:this={grid} onscroll={onScroll}>
      {#each files as name, i (name)}
        {@const isSelected = selected.has(name)}
        <button
          class="tile"
          class:selected={isSelected}
          title={name}
          onclick={(e) => onTileClick(i, name, e)}
        >
          <img src={thumbURL(name)} alt={name} loading="lazy" decoding="async" />
          <span class="num">{pageNumber(name) ?? i + 1}</span>
          {#if selecting}
            <span class="pick" class:on={isSelected} aria-hidden="true">{isSelected ? '✓' : ''}</span>
          {/if}
        </button>
      {/each}
    </div>
  {:else}
    <div class="empty">
      <p>Downloaded images will appear here.</p>
    </div>
  {/if}
</section>

<style>
  .viewer {
    display: flex;
    flex-direction: column;
    height: 100%;
  }

  header {
    display: flex;
    flex-shrink: 0;
    align-items: center;
    gap: 10px;
    height: 56px;
    padding: 0 20px;
    border-bottom: 1px solid var(--border);
  }

  .count {
    color: var(--text-muted);
    font-variant-numeric: tabular-nums;
  }

  .folder-select {
    max-width: 260px;
    min-width: 0;
    height: 30px;
    padding: 0 8px;
    font: inherit;
    font-size: 13px;
    color: var(--text);
    background: var(--raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    outline: none;
  }

  .folder-select:focus {
    border-color: var(--accent);
  }

  .notice {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--ok);
  }

  .tools {
    display: flex;
    align-items: center;
    gap: 4px;
    margin-left: auto;
  }

  .tool {
    height: 30px;
    padding: 0 10px;
    color: var(--text-muted);
    font-size: 13px;
  }

  .tool.active {
    color: var(--accent);
  }

  .tool.resume {
    color: var(--accent);
  }

  .select-bar {
    display: flex;
    flex-shrink: 0;
    align-items: center;
    gap: 12px;
    height: 42px;
    padding: 0 20px;
    font-size: 13px;
    color: var(--text-muted);
    background: var(--panel);
    border-bottom: 1px solid var(--border);
  }

  .select-actions {
    display: flex;
    gap: 8px;
    margin-left: auto;
  }

  .tool.danger {
    color: var(--danger);
  }

  /* The grid takes the space below the header and scrolls itself. Without
     this it shrinks to fit the column and squashes the rows. */
  .grid {
    display: grid;
    flex: 1;
    min-height: 0;
    grid-template-columns: repeat(auto-fill, minmax(132px, 1fr));
    grid-auto-rows: max-content;
    align-content: start;
    gap: 14px;
    padding: 20px;
    overflow-y: auto;
  }

  .tile {
    position: relative;
    display: block;
    height: auto;
    padding: 0;
    aspect-ratio: 2 / 3;
    overflow: hidden;
    background: var(--raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
  }

  .tile:hover:not(:disabled) {
    background: var(--raised);
    border-color: var(--accent);
  }

  .tile.selected {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent);
  }

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    object-position: top;
  }

  .num {
    position: absolute;
    left: 6px;
    bottom: 6px;
    padding: 1px 6px;
    font-size: 11px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    background: rgb(0 0 0 / 0.65);
    color: #fff;
    border-radius: 4px;
  }

  .pick {
    position: absolute;
    top: 6px;
    right: 6px;
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    font-size: 12px;
    font-weight: 700;
    color: var(--accent-text);
    background: rgb(0 0 0 / 0.55);
    border: 1.5px solid #fff;
    border-radius: 4px;
  }

  .pick.on {
    background: var(--accent);
    border-color: var(--accent);
  }

  .empty {
    display: grid;
    flex: 1;
    place-items: center;
    color: var(--text-muted);
  }
</style>
