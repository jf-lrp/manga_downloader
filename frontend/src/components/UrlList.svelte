<script lang="ts">
  import { onMount } from 'svelte'
  import { SupportedSites } from '../../wailsjs/go/main/App'
  import { detectSite, isSeriesURL } from '../lib/site'
  import type { RowStatus } from '../lib/types'

  let {
    urls = $bindable(),
    disabled = false,
    statuses = {},
    onclearcompleted,
    onseries,
  }: {
    urls: string[]
    disabled?: boolean
    statuses?: Record<number, RowStatus>
    onclearcompleted?: () => void
    onseries?: (url: string) => void
  } = $props()

  let knownSites = $state<string[]>(['comix', 'mangafire'])
  let draft = $state('')
  let dragFrom = $state<number | null>(null)
  let dragOver = $state<number | null>(null)

  const hasCompleted = $derived(Object.values(statuses).some((s) => s?.state === 'done'))

  onMount(async () => {
    try {
      const sites = await SupportedSites()
      if (sites?.length) knownSites = sites
    } catch {
      // Keep the default list.
    }
  })

  function add(text: string) {
    const lines = text
      .split(/\r?\n/)
      .map((l) => l.trim())
      .filter(Boolean)
    if (lines.length === 1 && isSeriesURL(lines[0]) && onseries) {
      onseries(lines[0])
      return
    }
    const existing = new Set(urls)
    const added: string[] = []
    for (const line of lines) {
      if (existing.has(line)) continue
      existing.add(line)
      added.push(line)
    }
    if (added.length) urls = [...urls, ...added]
  }

  function rowLabel(st: RowStatus): string {
    switch (st.state) {
      case 'reading':
        return st.total > 0 ? `${st.done}/${st.total}` : 'reading'
      case 'downloading':
        return st.total > 0 ? `${st.done}/${st.total}` : 'saving'
      case 'done':
        return `✓ ${st.saved}`
      case 'failed':
        return 'failed'
      default:
        return 'queued'
    }
  }

  function submit() {
    add(draft)
    draft = ''
  }

  // Pasting several lines adds each as its own row.
  function onPaste(e: ClipboardEvent) {
    const text = e.clipboardData?.getData('text') ?? ''
    if (!/\r?\n/.test(text.trim())) return
    e.preventDefault()
    add(text)
  }

  function remove(i: number) {
    urls = urls.filter((_, j) => j !== i)
  }

  function drop(to: number) {
    if (dragFrom !== null && dragFrom !== to) {
      const next = [...urls]
      const [moved] = next.splice(dragFrom, 1)
      next.splice(to, 0, moved)
      urls = next
    }
    dragFrom = dragOver = null
  }
</script>

<section class="urls">
  <div class="head">
    <span class="label">Pages</span>
    <div class="head-actions">
      {#if hasCompleted && onclearcompleted && !disabled}
        <button class="ghost clear" onclick={onclearcompleted}>Clear completed</button>
      {/if}
      {#if urls.length}
        <button class="ghost clear" {disabled} onclick={() => (urls = [])}>Clear all</button>
      {/if}
    </div>
  </div>

  <form class="add" onsubmit={(e) => { e.preventDefault(); submit() }}>
    <input
      bind:value={draft}
      onpaste={onPaste}
      placeholder="Paste title, volume, or chapter URLs"
      spellcheck="false"
      {disabled}
    />
    <button type="submit" disabled={disabled || !draft.trim()}>Add</button>
  </form>

  {#if urls.length}
    <ol class="list">
      {#each urls as url, i (i + url)}
        {@const site = detectSite(url, knownSites)}
        {@const st = statuses[i]}
        <li
          class:dragging={dragFrom === i}
          class:over={dragOver === i && dragFrom !== i}
          draggable={!disabled}
          ondragstart={() => (dragFrom = i)}
          ondragover={(e) => { e.preventDefault(); dragOver = i }}
          ondrop={() => drop(i)}
          ondragend={() => (dragFrom = dragOver = null)}
        >
          <span class="grip" aria-hidden="true">⋮⋮</span>
          <span class="index">{i + 1}</span>
          <span class="badge {site}">{site}</span>
          <span class="url" title={url}>{url}</span>
          {#if isSeriesURL(url) && onseries && !disabled}
            <button type="button" class="ghost pick-btn" onclick={() => onseries(url)} title="Choose chapters or volumes from this series">
              Pick…
            </button>
          {/if}
          {#if st}
            <span class="row-status {st.state}" title={st.error ?? ''}>{rowLabel(st)}</span>
          {/if}
          <button class="ghost icon" aria-label="Remove" {disabled} onclick={() => remove(i)}>×</button>
        </li>
      {/each}
    </ol>
  {:else}
    <p class="empty">Images are saved in this order: page 1 top to bottom, then page 2, and so on.</p>
  {/if}
</section>

<style>
  .urls {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-height: 0;
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: 28px;
  }

  .head-actions {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .clear {
    height: 28px;
    padding: 0 8px;
    color: var(--text-muted);
  }

  .add {
    display: flex;
    gap: 8px;
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-height: 0;
    margin: 0;
    padding: 0;
    overflow-y: auto;
    list-style: none;
  }

  li {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 38px;
    padding: 0 4px 0 8px;
    background: var(--raised);
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
  }

  li.dragging {
    opacity: 0.4;
  }

  li.over {
    border-color: var(--accent);
  }

  .grip {
    color: var(--text-muted);
    font-size: 11px;
    letter-spacing: -2px;
    cursor: grab;
  }

  .index {
    min-width: 16px;
    color: var(--text-muted);
    font-variant-numeric: tabular-nums;
    text-align: right;
  }

  .badge {
    padding: 2px 6px;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 600;
    background: var(--hover);
    color: var(--text-muted);
  }

  .badge:not(.generic) {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent);
  }

  .url {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .row-status {
    flex-shrink: 0;
    padding: 1px 6px;
    border-radius: 4px;
    font-size: 11px;
    font-variant-numeric: tabular-nums;
    color: var(--text-muted);
    background: var(--hover);
  }

  .row-status.reading,
  .row-status.downloading {
    color: var(--accent);
  }

  .row-status.done {
    color: var(--ok);
  }

  .row-status.failed {
    color: var(--danger);
  }

  .pick-btn {
    flex-shrink: 0;
    height: 24px;
    padding: 0 7px;
    font-size: 11px;
    color: var(--accent);
  }

  .empty {
    margin: 0;
    color: var(--text-muted);
    line-height: 1.5;
  }
</style>
