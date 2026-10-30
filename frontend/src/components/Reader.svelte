<script lang="ts">
  import { onMount, tick, untrack } from 'svelte'
  import { fileURL, pageNumber } from '../lib/files'

  type Mode = 'strip' | 'single'
  type Fit = 'width' | 'height'

  const SETTINGS_KEY = 'readerSettings'
  const ZOOM_MIN = 0.25
  const ZOOM_MAX = 4
  const ZOOM_STEP = 0.1

  let { files, start, onclose }: { files: string[]; start: number; onclose: () => void } = $props()

  // start only picks the first page shown; the reader moves on from there.
  let index = $state(untrack(() => start))
  let mode = $state<Mode>('strip')
  let fit = $state<Fit>('width')
  let zoom = $state(1)
  let strip = $state<HTMLElement>()

  const current = $derived(files[index])
  const label = $derived(current ? `Page ${pageNumber(current) ?? index + 1}` : '')

  onMount(() => {
    try {
      const saved = JSON.parse(localStorage.getItem(SETTINGS_KEY) ?? '{}')
      if (saved.mode === 'strip' || saved.mode === 'single') mode = saved.mode
      if (saved.fit === 'width' || saved.fit === 'height') fit = saved.fit
    } catch {
      // Use the defaults.
    }
    scrollToIndex()
  })

  $effect(() => {
    try {
      localStorage.setItem(SETTINGS_KEY, JSON.stringify({ mode, fit }))
    } catch {
      // Remembering reader settings is a convenience only.
    }
  })

  // The current strip page is the first one reaching past 30% of the view.
  function onStripScroll() {
    if (!strip) return
    const line = strip.getBoundingClientRect().top + strip.clientHeight * 0.3
    const pages = strip.querySelectorAll<HTMLElement>('img')
    for (const page of pages) {
      if (page.getBoundingClientRect().bottom > line) {
        index = Number(page.dataset.index)
        return
      }
    }
  }

  async function scrollToIndex() {
    await tick()
    strip?.querySelector<HTMLElement>(`[data-index="${index}"]`)?.scrollIntoView({ block: 'start' })
  }

  async function setMode(next: Mode) {
    mode = next
    if (next === 'strip') scrollToIndex()
  }

  function go(delta: number) {
    index = Math.min(files.length - 1, Math.max(0, index + delta))
  }

  function setZoom(value: number) {
    zoom = Math.round(Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, value)) * 100) / 100
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') return onclose()
    if (e.key === '+' || e.key === '=') return setZoom(zoom + ZOOM_STEP)
    if (e.key === '-') return setZoom(zoom - ZOOM_STEP)
    if (e.key === '0') return setZoom(1)
    // In the strip, arrows and Page keys scroll natively.
    if (mode !== 'single') return
    if (['ArrowRight', 'ArrowDown', 'PageDown', ' '].includes(e.key)) {
      e.preventDefault()
      go(1)
    } else if (['ArrowLeft', 'ArrowUp', 'PageUp'].includes(e.key)) {
      e.preventDefault()
      go(-1)
    }
  }

  // Clicking the left third of a single page goes back, anywhere else forward.
  function onPageClick(e: MouseEvent) {
    const el = e.currentTarget as HTMLElement
    go(e.clientX - el.getBoundingClientRect().left < el.clientWidth / 3 ? -1 : 1)
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="reader" role="dialog" aria-label="Reader">
  <header>
    <span class="where">{label} <span class="muted">· {index + 1} of {files.length}</span></span>

    <div class="group" role="group" aria-label="Reading mode">
      <button class:on={mode === 'strip'} onclick={() => setMode('strip')}>Strip</button>
      <button class:on={mode === 'single'} onclick={() => setMode('single')}>Single</button>
    </div>

    <div class="group" role="group" aria-label="Fit">
      <button class:on={fit === 'width'} onclick={() => (fit = 'width')}>Fit width</button>
      <button class:on={fit === 'height'} onclick={() => (fit = 'height')}>Fit height</button>
    </div>

    <div class="group zoom" role="group" aria-label="Zoom">
      <button class="icon" aria-label="Zoom out" onclick={() => setZoom(zoom - ZOOM_STEP)}>−</button>
      <button class="pct" title="Reset zoom" onclick={() => setZoom(1)}>{Math.round(zoom * 100)}%</button>
      <button class="icon" aria-label="Zoom in" onclick={() => setZoom(zoom + ZOOM_STEP)}>+</button>
    </div>

    <button class="ghost icon close" aria-label="Close reader" onclick={onclose}>×</button>
  </header>

  <div class="pages fit-{fit}" style:--zoom={zoom}>
    {#if mode === 'strip'}
      <div class="strip" bind:this={strip} onscroll={onStripScroll}>
        {#each files as name, i (name)}
          <img src={fileURL(name)} alt={name} data-index={i} loading="lazy" decoding="async" />
        {/each}
      </div>
    {:else if current}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="single" onclick={onPageClick}>
        <img src={fileURL(current)} alt={current} />
      </div>
    {/if}
  </div>
</div>

<style>
  .reader {
    position: fixed;
    inset: 0;
    z-index: 10;
    display: flex;
    flex-direction: column;
    background: #0b0c0f;
  }

  header {
    display: flex;
    align-items: center;
    gap: 12px;
    height: 56px;
    padding: 0 12px 0 20px;
    background: var(--panel);
    border-bottom: 1px solid var(--border);
  }

  .where {
    flex: 1;
    min-width: 0;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .muted {
    color: var(--text-muted);
    font-weight: 400;
  }

  .group {
    display: flex;
    padding: 2px;
    background: var(--raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
  }

  .group button {
    height: 28px;
    padding: 0 10px;
    background: transparent;
    border: none;
    border-radius: 4px;
    color: var(--text-muted);
  }

  .group button.on {
    background: var(--hover);
    color: var(--text);
  }

  .group .icon {
    width: 28px;
    padding: 0;
  }

  .pct {
    min-width: 52px;
    font-variant-numeric: tabular-nums;
  }

  .close {
    font-size: 18px;
  }

  .pages {
    flex: 1;
    min-height: 0;
  }

  .strip,
  .single {
    height: 100%;
    overflow: auto;
  }

  .strip {
    display: flex;
    flex-direction: column;
    align-items: center;
    overflow-anchor: auto;
  }

  .strip img {
    display: block;
    flex-shrink: 0;
    /* Holds space for pages that have not loaded yet. */
    min-height: 200px;
  }

  .single {
    display: grid;
    place-items: center;
    cursor: pointer;
  }

  .fit-width img {
    width: calc(100% * var(--zoom));
    max-width: none;
    height: auto;
  }

  .fit-height img {
    height: calc((100vh - 56px) * var(--zoom));
    width: auto;
  }

  /* A strip wider than the window still reads better centered and capped. */
  .fit-width .strip img {
    width: min(calc(100% * var(--zoom)), calc(1000px * var(--zoom)));
  }
</style>
