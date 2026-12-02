<script lang="ts">
  import type { JobDone, JobEvent, Problem } from '../lib/types'

  let {
    running,
    last,
    done,
    error,
    onretry,
  }: {
    running: boolean
    last: JobEvent | null
    done: JobDone | null
    error: string
    onretry?: (pages: string[]) => void
  } = $props()

  let open = $state(false)

  const label = $derived.by(() => {
    if (!last) return 'Starting…'
    const n = `${last.done}/${last.total}`
    // With several pages, say which one the image counts belong to.
    const page = last.links > 1 ? `Page ${last.link} of ${last.links} · ` : ''
    switch (last.kind) {
      case 'discovering':
        if (last.total > 0) {
          return last.links > 1
            ? `Reading page ${last.link} of ${last.links} · ${last.done}/${last.total}`
            : `Reading · ${last.done}/${last.total}`
        }
        return last.links > 1 ? `Reading page ${last.link} of ${last.links}…` : 'Reading page…'
      case 'saved':
        return `${page}Saved ${n}: ${last.file}`
      case 'skipped':
        return `${page}Skipped ${n}: ${last.reason}`
      case 'failed':
        return `${page}Failed ${n}: ${last.reason}`
      case 'converted':
        return `Finishing up: ${last.file}`
    }
  })

  const fraction = $derived(last && last.total ? last.done / last.total : null)

  const result = $derived(done?.result)
  const groups = $derived<[string, Problem[]][]>(
    result
      ? (
          [
            ['Failed', result.failed ?? []],
            ['Skipped', result.skipped ?? []],
            ['Kept in original type', result.notConverted ?? []],
          ] as [string, Problem[]][]
        ).filter(([, list]) => list.length)
      : [],
  )
</script>

<footer class:open>
  {#if open && groups.length}
    <div class="details">
      {#each groups as [title, list]}
        <h3 class="label">{title} · {list.length}</h3>
        <ul>
          {#each list as p}
            <li><span class="url" title={p.url}>{p.url}</span><span class="reason">{p.reason}</span></li>
          {/each}
        </ul>
      {/each}
    </div>
  {/if}

  <div class="bar">
    {#if error}
      <span class="error">{error}</span>
    {:else if running}
      <div class="track" class:indeterminate={fraction === null}>
        <div class="fill" style:width={fraction === null ? null : `${fraction * 100}%`}></div>
      </div>
      <span class="status" title={label}>{label}</span>
    {:else if result}
      <span class="stats">
        {#if done?.cancelled}<span class="warn">Cancelled</span>{/if}
        <span>{result.found} found</span>
        <span class="ok">{result.saved?.length ?? 0} saved</span>
        {#if result.skipped?.length}<span>{result.skipped.length} skipped</span>{/if}
        {#if result.failed?.length}<span class="bad">{result.failed.length} failed</span>{/if}
        {#if result.archives?.length}<span class="ok">{result.archives.length} CBZ</span>{/if}
        {#if result.unmeasured}<span title="Their pixel size could not be read, so the size filter did not apply">{result.unmeasured} unmeasured</span>{/if}
      </span>
      {#if done?.error}<span class="error">{done.error}</span>{/if}
      <div class="bar-actions">
        {#if result.failedPages?.length && onretry}
          <button class="ghost details-toggle" onclick={() => onretry(result.failedPages!)}>
            Retry failed ({result.failedPages.length})
          </button>
        {/if}
        {#if groups.length}
          <button class="ghost details-toggle" onclick={() => (open = !open)}>{open ? 'Hide details' : 'Details'}</button>
        {/if}
      </div>
    {:else}
      <span class="status muted">Ready</span>
    {/if}
  </div>
</footer>

<style>
  footer {
    border-top: 1px solid var(--border);
    background: var(--panel);
  }

  .bar {
    display: flex;
    align-items: center;
    gap: 14px;
    height: 48px;
    padding: 0 20px;
  }

  .track {
    position: relative;
    flex: 0 0 220px;
    height: 6px;
    overflow: hidden;
    background: var(--raised);
    border-radius: 3px;
  }

  .fill {
    height: 100%;
    background: var(--accent);
    border-radius: 3px;
    transition: width 0.2s ease;
  }

  .indeterminate .fill {
    position: absolute;
    width: 30%;
    animation: slide 1.1s ease-in-out infinite;
  }

  @keyframes slide {
    from { left: -30%; }
    to { left: 100%; }
  }

  .status {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .muted { color: var(--text-muted); }
  .ok { color: var(--ok); }
  .warn { color: var(--warn); }
  .bad, .error { color: var(--danger); }

  .stats {
    display: flex;
    gap: 14px;
    font-variant-numeric: tabular-nums;
  }

  .bar-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-left: auto;
  }

  .details-toggle {
    height: 30px;
  }

  .details {
    max-height: 220px;
    padding: 12px 20px 4px;
    overflow-y: auto;
    user-select: text;
  }

  h3 {
    margin: 0 0 6px;
  }

  ul {
    margin: 0 0 12px;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    gap: 12px;
    padding: 4px 0;
    font-size: 13px;
  }

  li .url {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-muted);
  }

  li .reason {
    flex: 0 0 auto;
    max-width: 50%;
  }
</style>
