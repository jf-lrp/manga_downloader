<script lang="ts">
  export interface FilterValues {
    minKB: number
    minWidth: number
    minHeight: number
    types: string[]
  }

  const TYPES = ['jpg', 'png', 'webp', 'gif', 'avif']

  let { filters = $bindable(), disabled = false }: { filters: FilterValues; disabled?: boolean } = $props()

  let open = $state(false)

  const summary = $derived.by(() => {
    const parts: string[] = []
    if (filters.minKB > 0) parts.push(`≥ ${filters.minKB} KB`)
    if (filters.minWidth > 0 || filters.minHeight > 0) {
      parts.push(`≥ ${filters.minWidth || 0}×${filters.minHeight || 0} px`)
    }
    if (filters.types.length) parts.push(filters.types.join(', '))
    return parts.length ? parts.join(' · ') : 'Off'
  })

  function toggleType(type: string) {
    filters.types = filters.types.includes(type)
      ? filters.types.filter((t) => t !== type)
      : [...filters.types, type]
  }

  // Empty or invalid input means no limit.
  function setNumber(key: 'minKB' | 'minWidth' | 'minHeight', value: string) {
    const n = Math.floor(Number(value))
    filters[key] = Number.isFinite(n) && n > 0 ? n : 0
  }
</script>

<section class="filters">
  <button class="ghost head" aria-expanded={open} onclick={() => (open = !open)}>
    <span class="label">Filters</span>
    <span class="summary">{summary}</span>
    <span class="chevron" class:open aria-hidden="true">›</span>
  </button>

  {#if open}
    <div class="body">
      <label>
        <span>Min file size</span>
        <span class="field">
          <input type="number" min="0" placeholder="0" value={filters.minKB || ''} {disabled}
            oninput={(e) => setNumber('minKB', e.currentTarget.value)} />
          <span class="unit">KB</span>
        </span>
      </label>
      <label>
        <span>Min width</span>
        <span class="field">
          <input type="number" min="0" placeholder="0" value={filters.minWidth || ''} {disabled}
            oninput={(e) => setNumber('minWidth', e.currentTarget.value)} />
          <span class="unit">px</span>
        </span>
      </label>
      <label>
        <span>Min height</span>
        <span class="field">
          <input type="number" min="0" placeholder="0" value={filters.minHeight || ''} {disabled}
            oninput={(e) => setNumber('minHeight', e.currentTarget.value)} />
          <span class="unit">px</span>
        </span>
      </label>
      <div class="types">
        <span>File types</span>
        <div class="chips">
          {#each TYPES as type}
            <button class="chip" class:on={filters.types.includes(type)} aria-pressed={filters.types.includes(type)}
              {disabled} onclick={() => toggleType(type)}>{type}</button>
          {/each}
        </div>
        <span class="hint">{filters.types.length ? 'Only these types are kept.' : 'None selected keeps every type.'}</span>
      </div>
    </div>
  {/if}
</section>

<style>
  .filters {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .head {
    justify-content: flex-start;
    gap: 10px;
    height: 28px;
    padding: 0;
  }

  .head:hover:not(:disabled) {
    background: transparent;
  }

  .summary {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    color: var(--text-muted);
    text-align: right;
    text-overflow: ellipsis;
  }

  .chevron {
    color: var(--text-muted);
    font-size: 18px;
    transition: transform 0.15s ease;
  }

  .chevron.open {
    transform: rotate(90deg);
  }

  .body {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 10px;
  }

  label,
  .types {
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .field {
    position: relative;
  }

  .field input {
    padding-right: 30px;
  }

  .unit {
    position: absolute;
    top: 50%;
    right: 10px;
    transform: translateY(-50%);
    pointer-events: none;
  }

  /* Hide the number spinners; the fields are short. */
  input::-webkit-inner-spin-button {
    -webkit-appearance: none;
  }

  .types {
    grid-column: 1 / -1;
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .chip {
    height: 28px;
    padding: 0 12px;
    border-radius: 14px;
    color: var(--text-muted);
  }

  .chip.on {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    border-color: var(--accent);
    color: var(--accent);
  }

  .hint {
    font-size: 12px;
  }
</style>
