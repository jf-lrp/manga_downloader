<script lang="ts">
  import { detectSite } from '../lib/site'

  let { urls = $bindable(), disabled = false }: { urls: string[]; disabled?: boolean } = $props()

  let draft = $state('')
  let dragFrom = $state<number | null>(null)
  let dragOver = $state<number | null>(null)

  function add(text: string) {
    const lines = text.split(/\r?\n/).map((l) => l.trim()).filter(Boolean)
    if (lines.length) urls = [...urls, ...lines]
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
    {#if urls.length}
      <button class="ghost clear" {disabled} onclick={() => (urls = [])}>Clear all</button>
    {/if}
  </div>

  <form class="add" onsubmit={(e) => { e.preventDefault(); submit() }}>
    <input
      bind:value={draft}
      onpaste={onPaste}
      placeholder="Paste chapter URLs, one per line"
      spellcheck="false"
      {disabled}
    />
    <button type="submit" disabled={disabled || !draft.trim()}>Add</button>
  </form>

  {#if urls.length}
    <ol class="list">
      {#each urls as url, i (i + url)}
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
          <span class="badge {detectSite(url)}">{detectSite(url)}</span>
          <span class="url" title={url}>{url}</span>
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

  .badge.comix,
  .badge.mangafire {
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

  .empty {
    margin: 0;
    color: var(--text-muted);
    line-height: 1.5;
  }
</style>
