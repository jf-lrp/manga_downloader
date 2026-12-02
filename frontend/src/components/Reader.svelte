<script lang="ts">
  import { onMount, tick, untrack } from 'svelte'
  import { WindowFullscreen, WindowIsFullscreen, WindowUnfullscreen } from '../../wailsjs/runtime/runtime'
  import { saveBookmark } from '../lib/bookmarks'
  import type { ChapterRef } from '../lib/chapters'
  import { fileURL, pageNumber } from '../lib/files'
  import { buildSpreads, spreadIndexForPage } from '../lib/spreads'

  type Mode = 'strip' | 'single' | 'double'
  type Fit = 'width' | 'height'
  type Direction = 'ltr' | 'rtl'

  const SETTINGS_KEY = 'readerSettings'
  const ZOOM_MIN = 0.25
  const ZOOM_MAX = 4
  const ZOOM_STEP = 0.1

  let {
    files,
    start,
    folder = '',
    chapterName = '',
    prevChapter = null,
    nextChapter = null,
    onchapter,
    onclose,
  }: {
    files: string[]
    start: number
    folder?: string
    chapterName?: string
    prevChapter?: ChapterRef | null
    nextChapter?: ChapterRef | null
    onchapter?: (path: string) => void
    onclose: () => void
  } = $props()

  // start only picks the first page shown; the reader moves on from there.
  let index = $state(untrack(() => start))
  let mode = $state<Mode>('strip')
  let fit = $state<Fit>('width')
  let dir = $state<Direction>('ltr')
  let coverOffset = $state(true)
  let zoom = $state(1)
  let strip = $state<HTMLElement>()
  let fullscreen = $state(false)
  let enteredFullscreen = false
  let hideBar = $state(false)
  let hoverTop = $state(false)
  let jumping = $state(false)
  let jumpDraft = $state('')
  let jumpInput = $state<HTMLInputElement>()
  let wide = $state<Set<string>>(new Set())
  let endPrompt = $state(false)
  let lastFolder = untrack(() => folder)
  let preloaded = new Set<string>()

  const spreads = $derived(buildSpreads(files, wide, coverOffset))
  const spreadIdx = $derived(spreadIndexForPage(spreads, index))
  const activeSpread = $derived(spreads[spreadIdx] ?? ([index] as const))
  const current = $derived(files[index])
  const barHidden = $derived(hideBar && !hoverTop && !jumping)

  const label = $derived.by(() => {
    if (!current) return ''
    if (mode === 'double' && activeSpread.length === 2) {
      const p1 = pageNumber(files[activeSpread[0]]) ?? activeSpread[0] + 1
      const p2 = pageNumber(files[activeSpread[1]]) ?? activeSpread[1] + 1
      return `Pages ${p1}–${p2}`
    }
    return `Page ${pageNumber(current) ?? index + 1}`
  })

  const progressText = $derived.by(() => {
    if (mode === 'double' && activeSpread.length === 2) {
      return `· ${activeSpread[0] + 1}–${activeSpread[1] + 1} of ${files.length}`
    }
    return `· ${index + 1} of ${files.length}`
  })

  onMount(() => {
    try {
      const saved = JSON.parse(localStorage.getItem(SETTINGS_KEY) ?? '{}')
      if (saved.mode === 'strip' || saved.mode === 'single' || saved.mode === 'double') mode = saved.mode
      if (saved.fit === 'width' || saved.fit === 'height') fit = saved.fit
      if (saved.dir === 'ltr' || saved.dir === 'rtl') dir = saved.dir
      if (typeof saved.coverOffset === 'boolean') coverOffset = saved.coverOffset
    } catch {
      // Use the defaults.
    }
    WindowIsFullscreen().then((fs) => (fullscreen = fs)).catch(() => {})
    scrollToIndex()
    return () => {
      if (enteredFullscreen) WindowUnfullscreen()
    }
  })

  $effect(() => {
    if (folder !== lastFolder) {
      lastFolder = folder
      preloaded.clear()
      untrack(() => {
        index = start
        wide = new Set()
        endPrompt = false
        if (mode === 'strip') scrollToIndex()
      })
    }
  })

  $effect(() => {
    if (files.length > 0 && index >= files.length) {
      index = files.length - 1
    }
  })

  $effect(() => {
    if (folder && current) {
      saveBookmark(folder, index, current)
    }
  })

  function markWide(name: string, img: HTMLImageElement) {
    if (img.naturalWidth > 0 && img.naturalHeight > 0 && img.naturalWidth > img.naturalHeight * 1.15) {
      if (!wide.has(name)) {
        wide = new Set([...wide, name])
      }
    }
  }

  $effect(() => {
    const targetFolder = folder
    if (!files.length || mode === 'strip') return
    const toPreload = new Set<string>()
    if (mode === 'single') {
      for (const offset of [1, 2, -1]) {
        const name = files[index + offset]
        if (name) toPreload.add(name)
      }
    } else {
      for (const offset of [1, 2, -1]) {
        const sp = spreads[spreadIdx + offset]
        if (!sp) continue
        for (const p of sp) {
          if (files[p]) toPreload.add(files[p])
        }
      }
    }
    let cancelled = false
    for (const name of toPreload) {
      if (preloaded.has(name)) continue
      preloaded.add(name)
      const img = new Image()
      img.onload = () => {
        if (!cancelled && folder === targetFolder) markWide(name, img)
      }
      img.src = fileURL(name, targetFolder)
    }
    return () => {
      cancelled = true
    }
  })

  $effect(() => {
    try {
      localStorage.setItem(SETTINGS_KEY, JSON.stringify({ mode, fit, dir, coverOffset }))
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

  function setMode(next: Mode) {
    mode = next
    endPrompt = false
    if (next === 'strip') scrollToIndex()
  }

  function go(delta: number) {
    if (mode === 'double') {
      if (delta > 0 && spreadIdx >= spreads.length - 1) {
        if (nextChapter) endPrompt = true
        return
      }
      endPrompt = false
      const target = spreads[Math.min(spreads.length - 1, Math.max(0, spreadIdx + delta))]
      if (target) index = target[0]
      return
    }
    if (delta > 0 && index >= files.length - 1) {
      if (nextChapter) endPrompt = true
      return
    }
    endPrompt = false
    index = Math.min(files.length - 1, Math.max(0, index + delta))
  }

  function setZoom(value: number) {
    zoom = Math.round(Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, value)) * 100) / 100
  }

  function toggleFullscreen() {
    if (fullscreen) {
      WindowUnfullscreen()
      fullscreen = false
      enteredFullscreen = false
      hideBar = false
    } else {
      WindowFullscreen()
      fullscreen = true
      enteredFullscreen = true
      hideBar = true
    }
  }

  async function openJump() {
    jumpDraft = String(index + 1)
    jumping = true
    await tick()
    jumpInput?.focus()
    jumpInput?.select()
  }

  function submitJump() {
    const n = Math.floor(Number(jumpDraft))
    jumping = false
    if (!Number.isFinite(n) || n < 1 || !files.length) return
    endPrompt = false
    index = Math.min(files.length - 1, Math.max(0, n - 1))
    if (mode === 'strip') scrollToIndex()
  }

  function onWheel(e: WheelEvent) {
    if (!e.ctrlKey) return
    e.preventDefault()
    setZoom(zoom + (e.deltaY < 0 ? ZOOM_STEP : -ZOOM_STEP))
  }

  function onKey(e: KeyboardEvent) {
    if (
      e.target instanceof HTMLInputElement ||
      e.target instanceof HTMLTextAreaElement ||
      e.target instanceof HTMLSelectElement
    ) {
      if (e.key === 'Escape' && jumping) {
        e.stopPropagation()
        jumping = false
      }
      return
    }
    if (e.key === 'Escape') {
      if (endPrompt) {
        endPrompt = false
        return
      }
      return onclose()
    }
    if (e.key === 'h' || e.key === 'H') {
      e.preventDefault()
      hideBar = !hideBar
      return
    }
    if (e.key === '[' && prevChapter && onchapter) {
      e.preventDefault()
      return onchapter(prevChapter.path)
    }
    if (e.key === ']' && nextChapter && onchapter) {
      e.preventDefault()
      return onchapter(nextChapter.path)
    }
    if (e.key === 'f' || e.key === 'F') {
      e.preventDefault()
      return toggleFullscreen()
    }
    if (e.key === '+' || e.key === '=') return setZoom(zoom + ZOOM_STEP)
    if (e.key === '-') return setZoom(zoom - ZOOM_STEP)
    if (e.key === '0') return setZoom(1)
    // In the strip, arrows and Page keys scroll natively.
    if (mode === 'strip') return
    const rtl = dir === 'rtl'
    if (e.key === 'ArrowRight') {
      e.preventDefault()
      go(rtl ? -1 : 1)
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault()
      go(rtl ? 1 : -1)
    } else if (['ArrowDown', 'PageDown', ' '].includes(e.key)) {
      e.preventDefault()
      go(1)
    } else if (['ArrowUp', 'PageUp'].includes(e.key)) {
      e.preventDefault()
      go(-1)
    }
  }

  // Clicking the left third goes back in LTR or forward in RTL.
  function onPageClick(e: MouseEvent) {
    const el = e.currentTarget as HTMLElement
    const leftSide = e.clientX - el.getBoundingClientRect().left < el.clientWidth / 3
    if (dir === 'rtl') go(leftSide ? 1 : -1)
    else go(leftSide ? -1 : 1)
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="reader" style:--header-h={hideBar ? '0px' : '56px'} role="dialog" aria-label="Reader">
  {#if hideBar}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="top-hover"
      onmouseenter={() => (hoverTop = true)}
      onmouseleave={() => (hoverTop = false)}
    ></div>
  {/if}

  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <header
    class:overlay={hideBar}
    class:hidden={barHidden}
    onmouseenter={() => (hoverTop = true)}
    onmouseleave={() => (hoverTop = false)}
  >
    <div class="where">
      {#if jumping}
        <form class="jump" onsubmit={(e) => { e.preventDefault(); submitJump() }}>
          <input
            bind:this={jumpInput}
            bind:value={jumpDraft}
            type="number"
            min="1"
            max={files.length}
            aria-label="Jump to page"
            onblur={() => (jumping = false)}
          />
          <span class="muted">of {files.length}</span>
        </form>
      {:else}
        <button class="ghost where-btn" title="Click to jump to a page" onclick={openJump}>
          {label} <span class="muted">{progressText}</span>
        </button>
      {/if}
    </div>

    {#if (prevChapter || nextChapter) && onchapter}
      <div class="group chapters" role="group" aria-label="Chapters">
        <button
          class="icon"
          disabled={!prevChapter}
          title={prevChapter ? `Previous: ${prevChapter.name} ([)` : 'No previous chapter'}
          aria-label="Previous chapter"
          onclick={() => prevChapter && onchapter(prevChapter.path)}
        >
          ‹
        </button>
        {#if chapterName}
          <span class="chap-name" title={chapterName}>{chapterName}</span>
        {/if}
        <button
          class="icon"
          disabled={!nextChapter}
          title={nextChapter ? `Next: ${nextChapter.name} (])` : 'No next chapter'}
          aria-label="Next chapter"
          onclick={() => nextChapter && onchapter(nextChapter.path)}
        >
          ›
        </button>
      </div>
    {/if}

    <div class="group" role="group" aria-label="Reading mode">
      <button class:on={mode === 'strip'} onclick={() => setMode('strip')}>Strip</button>
      <button class:on={mode === 'single'} onclick={() => setMode('single')}>Single</button>
      <button class:on={mode === 'double'} onclick={() => setMode('double')}>Double</button>
    </div>

    {#if mode !== 'strip'}
      <div class="group" role="group" aria-label="Reading direction">
        <button class:on={dir === 'ltr'} onclick={() => (dir = 'ltr')} title="Left-to-right">LTR</button>
        <button class:on={dir === 'rtl'} onclick={() => (dir = 'rtl')} title="Right-to-left (manga)">RTL</button>
      </div>
    {/if}

    {#if mode === 'double'}
      <div class="group" role="group" aria-label="Cover offset">
        <button
          class:on={coverOffset}
          onclick={() => (coverOffset = !coverOffset)}
          title="Keep page 1 solo so spreads pair 2–3, 4–5"
        >
          Cover
        </button>
      </div>
    {/if}

    <div class="group" role="group" aria-label="Fit">
      <button class:on={fit === 'width'} onclick={() => (fit = 'width')}>Fit width</button>
      <button class:on={fit === 'height'} onclick={() => (fit = 'height')}>Fit height</button>
    </div>

    <div class="group zoom" role="group" aria-label="Zoom">
      <button class="icon" aria-label="Zoom out" onclick={() => setZoom(zoom - ZOOM_STEP)}>−</button>
      <button class="pct" title="Reset zoom" onclick={() => setZoom(1)}>{Math.round(zoom * 100)}%</button>
      <button class="icon" aria-label="Zoom in" onclick={() => setZoom(zoom + ZOOM_STEP)}>+</button>
    </div>

    <button
      class="ghost icon"
      class:pin-active={hideBar}
      aria-label={hideBar ? 'Pin toolbar' : 'Hide toolbar'}
      title={hideBar ? 'Pin toolbar (H)' : 'Hide toolbar (H)'}
      onclick={() => (hideBar = !hideBar)}
    >
      ▾
    </button>
    <button
      class="ghost icon"
      aria-label={fullscreen ? 'Exit fullscreen' : 'Fullscreen'}
      title={fullscreen ? 'Exit fullscreen (F)' : 'Fullscreen (F)'}
      onclick={toggleFullscreen}
    >
      ⛶
    </button>
    <button class="ghost icon close" aria-label="Close reader" onclick={onclose}>×</button>
  </header>

  <div class="pages fit-{fit}" style:--zoom={zoom} onwheel={onWheel}>
    {#if mode === 'strip'}
      <div class="strip" bind:this={strip} onscroll={onStripScroll}>
        {#each files as name, i (`${folder}\0${name}`)}
          <img
            src={fileURL(name, folder)}
            alt={name}
            data-index={i}
            loading="lazy"
            decoding="async"
            onload={(e) => markWide(name, e.currentTarget as HTMLImageElement)}
          />
        {/each}
        {#if nextChapter && onchapter}
          <div class="end-card">
            <span class="muted">End of {chapterName || 'chapter'}</span>
            <div class="end-actions">
              <button class="primary" onclick={() => onchapter(nextChapter.path)}>
                Next: {nextChapter.name} →
              </button>
              <button class="ghost" onclick={onclose}>Close</button>
            </div>
          </div>
        {/if}
      </div>
    {:else if mode === 'double'}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div
        class="double"
        class:rtl={dir === 'rtl'}
        class:solo={activeSpread.length === 1}
        onclick={onPageClick}
      >
        {#each activeSpread as p (`${folder}\0${files[p]}`)}
          <img
            src={fileURL(files[p], folder)}
            alt={files[p]}
            onload={(e) => markWide(files[p], e.currentTarget as HTMLImageElement)}
          />
        {/each}
      </div>
    {:else if current}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="single" onclick={onPageClick}>
        <img
          src={fileURL(current, folder)}
          alt={current}
          onload={(e) => markWide(current, e.currentTarget as HTMLImageElement)}
        />
      </div>
    {/if}

    {#if endPrompt && nextChapter && onchapter && mode !== 'strip'}
      <div class="end-banner">
        <span>End of {chapterName || 'chapter'}</span>
        <button class="primary" onclick={() => onchapter(nextChapter.path)}>
          Next: {nextChapter.name} →
        </button>
        <button class="ghost" onclick={() => (endPrompt = false)}>Dismiss</button>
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

  .top-hover {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    z-index: 2;
    height: 14px;
  }

  header {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 56px;
    padding: 0 12px 0 20px;
    background: var(--panel);
    border-bottom: 1px solid var(--border);
    transition: transform 0.18s ease, opacity 0.18s ease;
  }

  header.overlay {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    z-index: 3;
  }

  header.hidden {
    transform: translateY(-100%);
    opacity: 0;
    pointer-events: none;
  }

  .pin-active {
    color: var(--accent);
  }

  .chapters {
    align-items: center;
  }

  .chap-name {
    max-width: 140px;
    padding: 0 6px;
    overflow: hidden;
    font-size: 12px;
    color: var(--text-muted);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .where {
    flex: 1;
    min-width: 0;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .where-btn {
    height: 30px;
    padding: 0 8px;
    margin-left: -8px;
    font-weight: 600;
  }

  .jump {
    display: inline-flex;
    align-items: center;
    gap: 8px;
  }

  .jump input {
    width: 72px;
    height: 28px;
    padding: 0 8px;
    font-variant-numeric: tabular-nums;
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
    position: relative;
    flex: 1;
    min-height: 0;
  }

  .strip,
  .single,
  .double {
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

  .double {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    cursor: pointer;
  }

  .double.rtl {
    flex-direction: row-reverse;
  }

  .fit-width img {
    width: calc(100% * var(--zoom));
    max-width: none;
    height: auto;
  }

  .fit-height img {
    height: calc((100vh - var(--header-h, 56px)) * var(--zoom));
    width: auto;
  }

  /* A strip wider than the window still reads better centered and capped. */
  .fit-width .strip img {
    width: min(calc(100% * var(--zoom)), calc(1000px * var(--zoom)));
  }

  .fit-width .double img,
  .fit-height .double img {
    max-width: calc(50% * var(--zoom));
    max-height: calc((100vh - var(--header-h, 56px)) * var(--zoom));
    width: auto;
    height: auto;
    object-fit: contain;
  }

  .fit-width .double.solo img,
  .fit-height .double.solo img {
    max-width: calc(100% * var(--zoom));
  }

  .end-card {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 12px;
    padding: 36px 20px 56px;
  }

  .end-actions {
    display: flex;
    gap: 8px;
  }

  .end-banner {
    position: absolute;
    bottom: 20px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 4;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 10px 14px;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: 0 8px 28px rgb(0 0 0 / 0.45);
  }
</style>
