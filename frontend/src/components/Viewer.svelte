<script lang="ts">
  import { pageNumber, thumbURL } from '../lib/files'

  let {
    files,
    live = false,
    onrefresh,
    onopen,
  }: { files: string[]; live?: boolean; onrefresh: () => void; onopen?: (index: number) => void } = $props()

  let grid = $state<HTMLElement>()
  // During a download, follow new images while the grid is at the bottom.
  let following = true

  function onScroll() {
    if (!grid) return
    following = grid.scrollHeight - grid.scrollTop - grid.clientHeight < 40
  }

  $effect(() => {
    files.length
    if (live && following && grid) grid.scrollTo({ top: grid.scrollHeight })
  })
</script>

<section class="viewer">
  <header>
    <span class="label">Images</span>
    <span class="count">{files.length}</span>
    <button class="ghost refresh" onclick={onrefresh}>Refresh</button>
  </header>

  {#if files.length}
    <div class="grid" bind:this={grid} onscroll={onScroll}>
      {#each files as name, i (name)}
        <button class="tile" title={name} onclick={() => onopen?.(i)}>
          <img src={thumbURL(name)} alt={name} loading="lazy" decoding="async" />
          <span class="num">{pageNumber(name) ?? i + 1}</span>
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

  .refresh {
    margin-left: auto;
    height: 30px;
    color: var(--text-muted);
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

  .empty {
    display: grid;
    flex: 1;
    place-items: center;
    color: var(--text-muted);
  }
</style>
