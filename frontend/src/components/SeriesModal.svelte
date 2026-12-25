<script lang="ts">
  import { flushSync, onMount } from 'svelte'
  import { CancelSeries, FetchSeries } from '../../wailsjs/go/main/App'
  import type { sites } from '../../wailsjs/go/models'
  import { EventsOn } from '../../wailsjs/runtime/runtime'
  import { parseRangeSpec } from '../lib/ranges'
  import {
    bulkPick,
    countLanguages,
    countOtherLanguage,
    countTypes,
    filterRows,
    formatCount,
    listGroups,
    mergeItems,
    parsePrefs,
    progressText,
    rowsBetween,
    selectionText,
    sortRows,
    visibleRange,
    type ItemType,
    type Row,
    type SeriesItem,
  } from '../lib/series'
  import type { SeriesProgress } from '../lib/types'
  import { folderTags } from '../lib/versions'

  let {
    seriesURL,
    showBrowser = false,
    onadd,
    onclose,
  }: {
    seriesURL: string
    showBrowser?: boolean
    // urls are in chapter order; tags holds the folder tag of those that need one.
    onadd: (urls: string[], tags: Record<string, string>) => void
    onclose: () => void
  } = $props()

  const PREFS_KEY = 'seriesVersionPrefs'
  const FLUSH_MS = 150
  const POINTER_MS = 2000
  // Rows have a fixed height so only those in view need rendering. Keep
  // ROW_HEIGHT in step with .row below: its height plus a 4px gap.
  const ROW_HEIGHT = 40
  const LIST_PADDING = 10

  let status = $state<'loading' | 'done' | 'stopped' | 'failed'>('loading')
  let error = $state('')
  let warning = $state('')
  let title = $state('')
  let site = $state('')
  let loaded = $state(0)
  let total = $state(0)
  let chapters = $state.raw<readonly Row[]>([])
  let volumes = $state.raw<readonly Row[]>([])

  let tab = $state<'chapters' | 'volumes'>('chapters')
  let selected = $state.raw<ReadonlySet<string>>(new Set())
  let anchorURL = ''
  let pointerMoved = 0
  let rangeSpec = $state('')
  let search = $state('')
  let lang = $state('')
  let type = $state('')
  let group = $state('')
  let prefs = $state(loadPrefs())

  let list = $state<HTMLElement>()
  let listHeight = $state(0)
  let scrollTop = $state(0)
  let activeURL = $state('')

  // Each load gets a number, so a late answer from an earlier one is ignored.
  let run = 0
  let pending: SeriesItem[] = []
  let received = new Set<string>()
  let flushTimer: ReturnType<typeof setTimeout> | undefined

  function loadPrefs() {
    try {
      return parsePrefs(localStorage.getItem(PREFS_KEY))
    } catch {
      return parsePrefs(null)
    }
  }

  $effect(() => {
    const raw = JSON.stringify(prefs)
    try {
      localStorage.setItem(PREFS_KEY, raw)
    } catch {
      // Not remembered; nothing else depends on it.
    }
  })

  onMount(() => {
    const off = EventsOn('series:update', onUpdate)
    load()
    return () => {
      off()
      run++
      clearTimeout(flushTimer)
      if (status === 'loading') void CancelSeries()
    }
  })

  async function load() {
    const current = ++run
    status = 'loading'
    error = ''
    warning = ''
    loaded = 0
    total = 0
    pending = []
    received = new Set()
    try {
      const res = await FetchSeries(seriesURL, showBrowser)
      if (current === run) finish(res)
    } catch (e) {
      if (current !== run) return
      flush()
      error = String(e)
      status = 'failed'
    }
  }

  function stop() {
    if (status !== 'loading') return
    flush()
    run++
    status = 'stopped'
    void CancelSeries()
  }

  function onUpdate(ev: SeriesProgress) {
    if (status !== 'loading' || ev.url !== seriesURL) return
    if (ev.title) title = ev.title
    if (ev.total) total = ev.total
    for (const item of ev.items ?? []) {
      received.add(item.url)
      pending.push(item)
    }
    // A timer rather than an animation frame, which stops while minimized.
    flushTimer ??= setTimeout(flush, FLUSH_MS)
  }

  function flush() {
    clearTimeout(flushTimer)
    flushTimer = undefined
    loaded = received.size
    if (!pending.length) return
    const items = pending
    pending = []
    keepPlace(() => {
      chapters = mergeItems(chapters, items.filter((i) => i.kind !== 'volume'), prefs.lang)
      volumes = mergeItems(volumes, items.filter((i) => i.kind === 'volume'), prefs.lang)
    })
    showFilledTab()
  }

  function finish(res: sites.SeriesInfo) {
    clearTimeout(flushTimer)
    flushTimer = undefined
    const buffered = pending
    pending = []
    keepPlace(() => {
      let nextChapters = mergeItems([], res.chapters ?? [], prefs.lang)
      let nextVolumes = mergeItems([], res.volumes ?? [], prefs.lang)
      if (res.warning) {
        // The lists are incomplete, so also keep what arrived some other way.
        const extra = [...chapters, ...volumes].map((r) => r.item).concat(buffered)
        nextChapters = mergeItems(nextChapters, extra.filter((i) => i.kind !== 'volume'), prefs.lang)
        nextVolumes = mergeItems(nextVolumes, extra.filter((i) => i.kind === 'volume'), prefs.lang)
      }
      chapters = nextChapters
      volumes = nextVolumes
    })
    title = res.title || title
    site = res.site
    warning = res.warning ?? ''
    status = 'done'

    const known = new Set([...chapters, ...volumes].map((r) => r.url))
    if ([...selected].some((u) => !known.has(u))) {
      selected = new Set([...selected].filter((u) => known.has(u)))
    }
    showFilledTab()
    if (lang && !languages.some((l) => l.lang === lang)) lang = ''
    if (type && !types[type as ItemType]) type = ''
    if (group && !groups.includes(group)) group = ''
  }

  function showFilledTab() {
    if (!chapters.length && volumes.length) setTab('volumes')
    else if (chapters.length && !volumes.length) setTab('chapters')
  }

  // Runs a change to the rows without moving the one the user is looking at:
  // the row under the pointer, else the first in view. An untouched list stays
  // at the top, even with the pointer resting on it.
  function keepPlace(update: () => void) {
    const inUse = scrollTop > 0 || selected.size > 0 || Date.now() - pointerMoved < POINTER_MS
    const hovered = inUse
      ? list?.querySelector<HTMLElement>('.row:hover')?.dataset.index
      : undefined
    let index = -1
    if (hovered !== undefined) index = Number(hovered)
    else if (scrollTop > 0) index = Math.floor(Math.max(0, scrollTop - LIST_PADDING) / ROW_HEIGHT)
    const url = visible[index]?.url
    update()
    const next = url === undefined ? undefined : indexByURL.get(url)
    if (!list || next === undefined || next === index) return
    const target = list.scrollTop + (next - index) * ROW_HEIGHT
    flushSync() // The list has to grow before it can scroll further.
    list.scrollTop = target
    scrollTop = list.scrollTop
  }

  const rows = $derived(tab === 'volumes' ? volumes : chapters)
  const hasRows = $derived(chapters.length + volumes.length > 0)
  const unit = $derived(tab === 'volumes' ? 'volume' : 'chapter')

  const languages = $derived(countLanguages(rows, prefs.lang))
  const types = $derived(countTypes(rows))
  const groups = $derived(listGroups(rows))
  const hasTypes = $derived(types.official + types.unofficial > 0)
  // The remembered language stays an option when this series does not have it.
  const preferredOptions = $derived(
    languages.some((l) => l.lang === prefs.lang)
      ? languages
      : [{ lang: prefs.lang, language: prefs.language }, ...languages],
  )

  const visible = $derived(filterRows(rows, { search, lang, type, group }))
  const indexByURL = $derived(new Map(visible.map((r, i) => [r.url, i])))
  const canPickMore = $derived(bulkPick(visible, rows, selected, prefs).length > 0)
  const anyVisibleSelected = $derived(selected.size > 0 && visible.some((r) => selected.has(r.url)))
  const allPicked = $derived(!canPickMore && anyVisibleSelected)
  const otherLanguage = $derived(
    prefs.oneVersion ? countOtherLanguage(rows, selected, prefs.lang) : 0,
  )

  const activeIndex = $derived(indexByURL.get(activeURL) ?? -1)
  // Indexes of the rows to render: those in view, plus the active row so
  // scrolling does not drop keyboard focus.
  const rendered = $derived.by(() => {
    const [from, to] = visibleRange(scrollTop - LIST_PADDING, listHeight, ROW_HEIGHT, visible.length)
    const indexes = Array.from({ length: to - from }, (_, i) => from + i)
    if (activeIndex >= 0 && activeIndex < from) indexes.unshift(activeIndex)
    else if (activeIndex >= to) indexes.push(activeIndex)
    return indexes
  })
  const tabStop = $derived(
    activeIndex >= 0
      ? activeIndex
      : Math.min(Math.ceil(Math.max(0, scrollTop - LIST_PADDING) / ROW_HEIGHT), visible.length - 1),
  )

  // Filtering shows the matches from the top.
  $effect(() => {
    void [search, lang, type, group, tab]
    list?.scrollTo(0, 0)
  })

  function setTab(next: 'chapters' | 'volumes') {
    if (next === tab) return
    tab = next
    selected = new Set()
    anchorURL = ''
    activeURL = ''
    rangeSpec = ''
    search = ''
    lang = ''
    type = ''
    group = ''
  }

  function setPreferredLanguage(code: string) {
    const option = preferredOptions.find((l) => l.lang === code)
    if (!option) return
    prefs.lang = code
    prefs.language = option.language
    keepPlace(() => {
      chapters = sortRows(chapters, code)
      volumes = sortRows(volumes, code)
    })
  }

  function add(urls: string[]) {
    selected = new Set([...selected, ...urls])
  }

  function remove(rows: readonly Row[]) {
    const next = new Set(selected)
    for (const row of rows) next.delete(row.url)
    selected = next
  }

  function toggleRow(i: number, e: MouseEvent) {
    const row = visible[i]
    const anchor = e.shiftKey ? indexByURL.get(anchorURL) : undefined
    const adding = !selected.has(row.url)
    if (anchor !== undefined) {
      const range = rowsBetween(visible, anchor, i, prefs.oneVersion)
      if (adding) add(bulkPick(range, rows, selected, prefs))
      else remove(range)
    } else if (adding) {
      add([row.url])
    } else {
      remove([row])
    }
    anchorURL = row.url
    activeURL = row.url
  }

  function toggleAllVisible() {
    if (allPicked) remove(visible)
    else add(bulkPick(visible, rows, selected, prefs))
  }

  function applyRange() {
    const match = parseRangeSpec(rangeSpec)
    const inRange = visible.filter((r) => match(r.item.number))
    add(bulkPick(inRange, rows, selected, prefs))
  }

  function submit() {
    if (!selected.size) return
    flush()
    const urls = rows.filter((r) => selected.has(r.url)).map((r) => r.url)
    const allTags = folderTags(rows.map((r) => r.item))
    const tags: Record<string, string> = {}
    for (const url of urls) if (allTags[url]) tags[url] = allTags[url]
    onadd(urls, tags)
  }

  function onListKey(e: KeyboardEvent) {
    const page = Math.max(1, Math.floor(listHeight / ROW_HEIGHT) - 1)
    const targets: Record<string, number> = {
      ArrowUp: tabStop - 1,
      ArrowDown: tabStop + 1,
      PageUp: tabStop - page,
      PageDown: tabStop + page,
      Home: 0,
      End: visible.length - 1,
    }
    if (!(e.key in targets) || !visible.length) return
    e.preventDefault()
    focusRow(Math.max(0, Math.min(targets[e.key], visible.length - 1)))
  }

  function focusRow(i: number) {
    if (!list) return
    const top = i * ROW_HEIGHT
    const bottom = top + ROW_HEIGHT + 2 * LIST_PADDING
    if (top < list.scrollTop) list.scrollTop = top
    else if (bottom > list.scrollTop + listHeight) list.scrollTop = bottom - listHeight
    scrollTop = list.scrollTop
    activeURL = visible[i].url
    flushSync()
    list.querySelector<HTMLElement>(`[data-index="${i}"]`)?.focus({ preventScroll: true })
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onclose()
    }
  }
</script>

<svelte:window onkeydown={onKey} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div
    class="modal"
    class:filled={hasRows}
    role="dialog"
    aria-modal="true"
    aria-label="Choose chapters or volumes"
  >
    <header>
      <div class="title-wrap">
        <h2 {title}>{title || (status === 'loading' ? 'Loading series…' : 'Series')}</h2>
        {#if site}
          <span class="badge">{site}</span>
        {/if}
      </div>
      <button class="ghost icon" aria-label="Close" onclick={onclose}>×</button>
    </header>

    {#if !hasRows}
      <div class="center">
        {#if status === 'loading'}
          <div class="spinner" aria-hidden="true"></div>
          <p class="muted">Loading chapters and volumes from {seriesURL}…</p>
        {:else}
          <p class={error ? 'error' : 'muted'}>
            {error || warning || 'No chapters or volumes found.'}
          </p>
          <button type="button" onclick={load}>{error ? 'Retry' : 'Load again'}</button>
        {/if}
      </div>
    {:else}
      {#if status === 'loading'}
        <div class="progress">
          <div class="progress-row">
            <span class="muted">{progressText(loaded, total)}</span>
            <button type="button" class="small" onclick={stop}>Stop loading</button>
          </div>
          <div
            class="bar"
            class:unknown={!total}
            role="progressbar"
            aria-label="Loading chapters and volumes"
            aria-valuemin="0"
            aria-valuemax={total || undefined}
            aria-valuenow={total ? Math.min(loaded, total) : undefined}
          >
            <span style:width={total ? `${Math.min(100, (loaded / total) * 100)}%` : undefined}></span>
          </div>
        </div>
      {:else if error}
        <div class="notice failed" role="alert">
          <p>Loading failed, so this list is incomplete. {error}</p>
          <button type="button" class="small" onclick={load}>Retry</button>
        </div>
      {:else if status === 'stopped' || warning}
        <div class="notice" role="status">
          <p>{warning || 'Loading was stopped, so this list is incomplete.'}</p>
          <button type="button" class="small" onclick={load}>Load again</button>
        </div>
      {/if}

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
              Chapters ({formatCount(chapters.length)})
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === 'volumes'}
              class:on={tab === 'volumes'}
              onclick={() => setTab('volumes')}
            >
              Volumes ({formatCount(volumes.length)})
            </button>
          </div>
          <span class="tab-hint">Select chapters or volumes (switching clears selection).</span>
        {/if}

        <div class="filter-row">
          <input
            bind:value={search}
            placeholder="Filter by number, title, or group…"
            aria-label="Filter by number, title, or group"
            spellcheck="false"
          />
          {#if languages.length > 0}
            <select bind:value={lang} aria-label="Filter by language">
              <option value="">All languages ({formatCount(rows.length)})</option>
              {#each languages as l (l.lang)}
                <option value={l.lang}>{l.language} ({formatCount(l.count)})</option>
              {/each}
            </select>
          {/if}
          {#if hasTypes}
            <select bind:value={type} aria-label="Filter by type">
              <option value="">All types</option>
              <option value="official">Official ({formatCount(types.official)})</option>
              <option value="unofficial">Unofficial ({formatCount(types.unofficial)})</option>
            </select>
          {/if}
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
            aria-label="Range to select"
            spellcheck="false"
          />
          <button type="submit" disabled={!rangeSpec.trim()}>Select range</button>
          <button
            type="button"
            class="ghost"
            onclick={toggleAllVisible}
            disabled={!canPickMore && !anyVisibleSelected}
          >
            {allPicked ? 'None' : 'Select all'}
          </button>
        </form>

        <div class="version-row">
          <label title="Select range, Select all and shift-click pick a single version of each {unit}">
            <input type="checkbox" bind:checked={prefs.oneVersion} />
            One version per {unit}
          </label>
          {#if prefs.oneVersion && (languages.length > 0 || hasTypes)}
            <span class="prefer">Prefer</span>
            {#if languages.length > 0}
              <select
                value={prefs.lang}
                aria-label="Preferred language"
                onchange={(e) => setPreferredLanguage(e.currentTarget.value)}
              >
                {#each preferredOptions as l (l.lang)}
                  <option value={l.lang}>{l.language}</option>
                {/each}
              </select>
            {/if}
            {#if hasTypes}
              <select bind:value={prefs.type} aria-label="Preferred type">
                <option value="official">Official</option>
                <option value="unofficial">Unofficial</option>
              </select>
            {/if}
          {/if}
          {#if prefs.oneVersion && status === 'loading'}
            <span class="version-hint">Picks from what has loaded so far</span>
          {/if}
        </div>
      </div>

      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div
        class="list"
        role="group"
        aria-label={tab === 'volumes' ? 'Volumes' : 'Chapters'}
        bind:this={list}
        bind:clientHeight={listHeight}
        onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
        onpointermove={() => (pointerMoved = Date.now())}
        onkeydown={onListKey}
      >
        {#if visible.length}
          <div class="canvas" style:height="{visible.length * ROW_HEIGHT + 2 * LIST_PADDING}px">
            {#each rendered as i (visible[i].url)}
              {@const { item, url } = visible[i]}
              {@const checked = selected.has(url)}
              <button
                type="button"
                class="row"
                class:checked
                role="checkbox"
                aria-checked={checked}
                tabindex={i === tabStop ? 0 : -1}
                data-index={i}
                style:top="{i * ROW_HEIGHT + LIST_PADDING}px"
                onclick={(e) => toggleRow(i, e)}
              >
                <span class="box" class:on={checked} aria-hidden="true">{checked ? '✓' : ''}</span>
                <span class="num">{item.label || item.number}</span>
                <span class="sub" title={item.title}>{item.title ?? ''}</span>
                {#if item.group}
                  <span class="grp" title={item.group}>{item.group}</span>
                {/if}
                {#if item.lang}
                  <span class="tag lang" title={item.language || undefined}>{item.lang.toUpperCase()}</span>
                {/if}
                {#if item.type === 'official'}
                  <span class="tag type official">Official</span>
                {:else if item.type === 'unofficial'}
                  <span class="tag type">Unofficial</span>
                {/if}
              </button>
            {/each}
          </div>
        {:else}
          <p class="empty-list">
            {rows.length ? `No ${unit}s match the filters.` : `No ${unit}s found.`}
          </p>
        {/if}
      </div>
    {/if}

    <footer>
      <span class="foot-count muted">
        {#if hasRows}
          {selectionText(selected.size, otherLanguage, prefs.language)}
        {/if}
      </span>
      <button type="button" class="ghost" onclick={onclose}>Cancel</button>
      <button type="button" class="primary" onclick={submit} disabled={!selected.size}>
        Add {selected.size ? formatCount(selected.size) : ''} {selected.size === 1 ? unit : `${unit}s`}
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
    grid-template-rows: minmax(0, 1fr);
    place-items: center;
    padding: 24px;
    background: rgb(0 0 0 / 0.6);
  }

  .modal {
    display: flex;
    flex-direction: column;
    width: min(760px, 100%);
    max-height: 100%;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    overflow: hidden;
  }

  /* A fixed height, so the dialog does not resize while rows arrive. */
  .modal.filled {
    height: min(760px, 100%);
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

  .progress {
    border-bottom: 1px solid var(--border);
  }

  .progress-row,
  .notice {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 20px;
    font-size: 13px;
    font-variant-numeric: tabular-nums;
  }

  .bar {
    height: 2px;
    overflow: hidden;
    background: var(--raised);
  }

  .bar span {
    display: block;
    height: 100%;
    background: var(--accent);
    transition: width 0.2s ease-out;
  }

  .bar.unknown span {
    width: 30%;
    animation: slide 1.4s ease-in-out infinite;
  }

  @keyframes slide {
    from { transform: translateX(-100%); }
    to { transform: translateX(335%); }
  }

  .notice {
    border-bottom: 1px solid color-mix(in srgb, var(--warn) 45%, transparent);
    background: color-mix(in srgb, var(--warn) 14%, transparent);
  }

  .notice.failed {
    border-color: color-mix(in srgb, var(--danger) 45%, transparent);
    background: color-mix(in srgb, var(--danger) 14%, transparent);
  }

  .notice p {
    max-height: 4.5em;
    margin: 0;
    overflow-y: auto;
    overflow-wrap: anywhere;
    user-select: text;
  }

  .small {
    flex-shrink: 0;
    height: 28px;
    padding: 0 10px;
    font-size: 13px;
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

  .filter-row input {
    flex: 1 1 200px;
  }

  .filter-row select {
    flex: 0 1 auto;
    max-width: 180px;
  }

  select {
    min-width: 0;
    height: 36px;
    padding: 0 10px;
    font: inherit;
    color: var(--text);
    background: var(--raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    text-overflow: ellipsis;
  }

  .version-row {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    font-size: 13px;
  }

  .version-row label {
    display: flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
  }

  .version-row input {
    width: 16px;
    height: 16px;
    margin: 0;
    padding: 0;
    accent-color: var(--accent);
    cursor: pointer;
  }

  .version-row input:focus-visible {
    outline: 2px solid var(--accent);
  }

  .version-row select {
    height: 30px;
    padding: 0 6px;
  }

  .prefer {
    margin-left: 12px;
    color: var(--text-muted);
  }

  .version-hint {
    margin-left: auto;
    font-size: 12px;
    color: var(--text-muted);
  }

  .list {
    flex: 1;
    min-height: 0;
    padding: 0 20px;
    overflow-y: auto;
    overflow-anchor: none;
  }

  .canvas {
    position: relative;
  }

  .row {
    position: absolute;
    left: 0;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 10px;
    width: 100%;
    height: 36px;
    padding: 0 10px;
    text-align: left;
    background: var(--raised);
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
  }

  .row:focus-visible {
    outline-offset: -2px;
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

  .tag {
    flex-shrink: 0;
    padding: 1px 6px;
    border: 1px solid color-mix(in srgb, var(--text-muted) 35%, transparent);
    border-radius: 4px;
    font-size: 11px;
    text-align: center;
    color: var(--text-muted);
  }

  .tag.lang {
    min-width: 50px;
    font-weight: 600;
    color: var(--text);
  }

  .tag.type {
    width: 74px;
  }

  .tag.official {
    border-color: transparent;
    font-weight: 600;
    background: color-mix(in srgb, var(--ok) 18%, transparent);
    color: color-mix(in srgb, var(--ok) 75%, var(--text));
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

  /* Leaves more room for the list in a small window. */
  @media (max-height: 720px) {
    .tab-hint {
      display: none;
    }

    .controls {
      gap: 8px;
      padding: 10px 20px;
    }
  }
</style>
