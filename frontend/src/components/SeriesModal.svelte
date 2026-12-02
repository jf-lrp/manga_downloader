<script lang="ts">
  import { onMount } from 'svelte'
  import { FetchSeries } from '../../wailsjs/go/main/App'
  import type { sites } from '../../wailsjs/go/models'
  import { parseRangeSpec } from '../lib/ranges'

  let {
    seriesURL,
    showBrowser = false,
    onadd,
    onclose,
  }: {
    seriesURL: string
    showBrowser?: boolean
    onadd: (urls: string[]) => void
    onclose: () => void
  } = $props()

  let loading = $state(true)
  let error = $state('')
  let info = $state<sites.SeriesInfo | null>(null)
  let tab = $state<'chapters' | 'volumes'>('chapters')
  let selected = $state<Set<string>>(new Set())
  let lastClicked = $state<number | null>(null)
  let rangeSpec = $state('')
  let search = $state('')
  let group = $state('')

  onMount(() => {
    load()
  })

  async function load() {
    loading = true
    error = ''
    try {
      const res = await FetchSeries(seriesURL, showBrowser)
      info = res
      tab = res.chapters?.length ? 'chapters' : 'volumes'
    } catch (e) {
      error = String(e)
    } finally {
      loading = false
    }
  }

  const chapters = $derived(info?.chapters ?? [])
  const volumes = $derived(info?.volumes ?? [])
  const rawItems = $derived(tab === 'volumes' ? volumes : chapters)

  const groups = $derived.by(() => {
    const set = new Set<string>()
    for (const item of rawItems) {
      if (item.group) set.add(item.group)
    }
    return [...set].sort((a, b) => a.localeCompare(b))
  })

  const visibleItems = $derived.by(() => {
    const q = search.trim().toLowerCase()
    return rawItems.filter((item) => {
      if (group && item.group !== group) return false
      if (!q) return true
      return (
        item.label.toLowerCase().includes(q) ||
        item.number.toLowerCase().includes(q) ||
        (item.title ?? '').toLowerCase().includes(q) ||
        (item.group ?? '').toLowerCase().includes(q)
      )
    })
  })

  const allVisibleSelected = $derived(
    visibleItems.length > 0 && visibleItems.every((item) => selected.has(item.url)),
  )

  function setTab(next: 'chapters' | 'volumes') {
    if (next === tab) return
    tab = next
    selected = new Set()
    lastClicked = null
    rangeSpec = ''
    search = ''
    group = ''
  }

  function toggleRow(i: number, url: string, e: MouseEvent) {
    const next = new Set(selected)
    if (e.shiftKey && lastClicked !== null) {
      const from = Math.min(lastClicked, i)
      const to = Math.max(lastClicked, i)
      const shouldAdd = !selected.has(url)
      for (let k = from; k <= to; k++) {
        const u = visibleItems[k]?.url
        if (!u) continue
        if (shouldAdd) next.add(u)
        else next.delete(u)
      }
    } else if (next.has(url)) {
      next.delete(url)
    } else {
      next.add(url)
    }
    selected = next
    lastClicked = i
  }

  function toggleAllVisible() {
    const next = new Set(selected)
    if (allVisibleSelected) {
      for (const item of visibleItems) next.delete(item.url)
    } else {
      for (const item of visibleItems) next.add(item.url)
    }
    selected = next
  }

  function applyRange() {
    const match = parseRangeSpec(rangeSpec)
    const next = new Set(selected)
    for (const item of visibleItems) {
      if (match(item.number)) next.add(item.url)
    }
    selected = next
  }

  function submit() {
    if (!selected.size) return
    const ordered = rawItems.filter((item) => selected.has(item.url)).map((item) => item.url)
    onadd(ordered)
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onclose()
    }
  }

  const unitWord = $derived.by(() => {
    const n = selected.size
    if (tab === 'volumes') return n === 1 ? 'volume' : 'volumes'
    return n === 1 ? 'chapter' : 'chapters'
  })
</script>

<svelte:window onkeydown={onKey} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div class="modal" role="dialog" aria-modal="true" aria-label="Choose chapters or volumes">
    <header>
      <div class="title-wrap">
        <h2>{info?.title || 'Loading series…'}</h2>
        {#if info?.site}
          <span class="badge">{info.site}</span>
        {/if}
      </div>
      <button class="ghost icon" aria-label="Close" onclick={onclose}>×</button>
    </header>

    {#if loading}
      <div class="center">
        <div class="spinner" aria-hidden="true"></div>
        <p class="muted">Loading chapters and volumes from {seriesURL}…</p>
      </div>
    {:else if error}
      <div class="center">
        <p class="error">{error}</p>
        <button type="button" onclick={load}>Retry</button>
      </div>
    {:else}
      <div class="controls">
        {#if chapters.length > 0 && volumes.length > 0}
          <div class="tabs" role="tablist" aria-label="Choose chapters or volumes">
            <button
              type="button"
              role="tab"
              aria-selected={tab === 'chapters'}
              class:on={tab === 'chapters'}
              onclick={() => setTab('chapters')}
            >
              Chapters ({chapters.length})
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === 'volumes'}
              class:on={tab === 'volumes'}
              onclick={() => setTab('volumes')}
            >
              Volumes ({volumes.length})
            </button>
          </div>
          <span class="tab-hint">Select chapters or volumes (switching clears selection).</span>
        {/if}

        <div class="filter-row">
          <input
            bind:value={search}
            placeholder="Filter by number, title, or group…"
            spellcheck="false"
          />
          {#if groups.length > 0}
            <select bind:value={group} aria-label="Filter by group">
              <option value="">All groups</option>
              {#each groups as g (g)}
                <option value={g}>{g}</option>
              {/each}
            </select>
          {/if}
        </div>

        <form class="range-row" onsubmit={(e) => { e.preventDefault(); applyRange() }}>
          <input
            bind:value={rangeSpec}
            placeholder="Range, e.g. 1-20 or 1, 5-10"
            spellcheck="false"
          />
          <button type="submit" disabled={!rangeSpec.trim()}>Select range</button>
          <button type="button" class="ghost" onclick={toggleAllVisible} disabled={!visibleItems.length}>
            {allVisibleSelected ? 'None' : 'Select all'}
          </button>
        </form>
      </div>

      <div class="list">
        {#if visibleItems.length}
          {#each visibleItems as item, i (item.url)}
            {@const checked = selected.has(item.url)}
            <button
              type="button"
              class="row"
              class:checked
              onclick={(e) => toggleRow(i, item.url, e)}
            >
              <span class="box" class:on={checked} aria-hidden="true">{checked ? '✓' : ''}</span>
              <span class="num">{item.label || item.number}</span>
              {#if item.title}
                <span class="sub" title={item.title}>{item.title}</span>
              {/if}
              {#if item.group}
                <span class="grp" title={item.group}>{item.group}</span>
              {/if}
            </button>
          {/each}
        {:else}
          <p class="empty-list">No {tab} match the current filter.</p>
        {/if}
      </div>
    {/if}

    <footer>
      <span class="foot-count muted">
        {#if !loading && !error}
          {selected.size} selected
        {/if}
      </span>
      <button type="button" class="ghost" onclick={onclose}>Cancel</button>
      <button type="button" class="primary" onclick={submit} disabled={loading || !selected.size}>
        Add {selected.size || ''} {unitWord}
      </button>
    </footer>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 25;
    display: grid;
    place-items: center;
    padding: 24px;
    background: rgb(0 0 0 / 0.6);
  }

  .modal {
    display: flex;
    flex-direction: column;
    width: min(620px, 100%);
    max-height: min(680px, 90vh);
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    overflow: hidden;
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 14px 16px 14px 20px;
    border-bottom: 1px solid var(--border);
  }

  .title-wrap {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }

  h2 {
    margin: 0;
    overflow: hidden;
    font-size: 15px;
    font-weight: 600;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .badge {
    flex-shrink: 0;
    padding: 2px 7px;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 600;
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent);
  }

  .center {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 48px 24px;
    text-align: center;
  }

  .spinner {
    width: 24px;
    height: 24px;
    border: 2.5px solid var(--border);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
  }

  @keyframes spin {
    to { transform: rotate(360deg); }
  }

  .controls {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px 20px;
    border-bottom: 1px solid var(--border);
  }

  .tabs {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 4px;
    padding: 3px;
    background: var(--raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
  }

  .tabs button {
    height: 30px;
    background: transparent;
    border: none;
    border-radius: 4px;
    color: var(--text-muted);
  }

  .tabs button.on {
    background: var(--hover);
    color: var(--text);
    font-weight: 600;
  }

  .tab-hint {
    font-size: 12px;
    color: var(--text-muted);
  }

  .filter-row,
  .range-row {
    display: flex;
    gap: 8px;
  }

  .filter-row select {
    max-width: 180px;
    height: 36px;
    padding: 0 10px;
    font: inherit;
    color: var(--text);
    background: var(--raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    outline: none;
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: 4px;
    flex: 1;
    min-height: 180px;
    padding: 12px 20px;
    overflow-y: auto;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 10px;
    width: 100%;
    height: auto;
    min-height: 36px;
    padding: 6px 10px;
    text-align: left;
    background: var(--raised);
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
  }

  .row.checked {
    border-color: color-mix(in srgb, var(--accent) 55%, transparent);
    background: color-mix(in srgb, var(--accent) 10%, var(--raised));
  }

  .box {
    display: grid;
    place-items: center;
    flex-shrink: 0;
    width: 16px;
    height: 16px;
    font-size: 11px;
    font-weight: 700;
    border: 1.5px solid var(--border);
    border-radius: 3px;
    color: var(--accent-text);
  }

  .box.on {
    background: var(--accent);
    border-color: var(--accent);
  }

  .num {
    flex-shrink: 0;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }

  .sub {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    color: var(--text-muted);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .grp {
    flex-shrink: 0;
    max-width: 140px;
    overflow: hidden;
    padding: 1px 6px;
    border-radius: 4px;
    font-size: 11px;
    color: var(--text-muted);
    background: var(--hover);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .empty-list {
    margin: 24px 0;
    text-align: center;
    color: var(--text-muted);
  }

  .muted {
    margin: 0;
    color: var(--text-muted);
  }

  .error {
    margin: 0;
    color: var(--danger);
  }

  footer {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 20px;
    border-top: 1px solid var(--border);
  }

  .foot-count {
    margin-right: auto;
    font-size: 13px;
    font-variant-numeric: tabular-nums;
  }
</style>
