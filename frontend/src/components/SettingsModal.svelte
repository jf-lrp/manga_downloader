<script lang="ts">
  import { onMount } from 'svelte'
  import { GetSettings, OpenLogsFolder, PickBrowser, SaveSettings } from '../../wailsjs/go/main/App'
  import { settings } from '../../wailsjs/go/models'

  let { onclose }: { onclose: () => void } = $props()

  let workers = $state(4)
  let browserPath = $state('')
  let loading = $state(true)
  let saving = $state(false)
  let err = $state('')

  onMount(async () => {
    try {
      const s = await GetSettings()
      workers = s.workers || 4
      browserPath = s.browserPath || ''
    } catch (e) {
      err = String(e)
    } finally {
      loading = false
    }
  })

  async function browse() {
    try {
      const picked = await PickBrowser()
      if (picked) browserPath = picked
    } catch (e) {
      err = String(e)
    }
  }

  async function openLogs() {
    try {
      await OpenLogsFolder()
    } catch (e) {
      err = String(e)
    }
  }

  async function save() {
    saving = true
    err = ''
    try {
      await SaveSettings(new settings.Settings({ workers, browserPath: browserPath.trim() }))
      onclose()
    } catch (e) {
      err = String(e)
    } finally {
      saving = false
    }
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
  <div class="modal" role="dialog" aria-modal="true" aria-label="Settings">
    <header>
      <h2>Settings</h2>
      <button class="ghost icon" aria-label="Close settings" onclick={onclose}>×</button>
    </header>

    {#if loading}
      <p class="muted">Loading…</p>
    {:else}
      <div class="body">
        <div class="field">
          <div class="field-head">
            <label for="workers-range">Concurrent downloads</label>
            <span class="val">{workers}</span>
          </div>
          <input id="workers-range" type="range" min="1" max="8" step="1" bind:value={workers} />
          <span class="hint">Parallel image downloads per chapter (default 4).</span>
        </div>

        <div class="field">
          <label for="browser-path">Browser executable</label>
          <div class="row">
            <input
              id="browser-path"
              bind:value={browserPath}
              placeholder="Auto-detect (Edge, Chrome, Brave, Vivaldi)"
              spellcheck="false"
            />
            <button type="button" onclick={browse}>Browse…</button>
            {#if browserPath}
              <button type="button" class="ghost" onclick={() => (browserPath = '')}>Reset</button>
            {/if}
          </div>
          <span class="hint">Leave blank to auto-detect an installed Chromium browser.</span>
        </div>

        <div class="field">
          <span class="field-label">Diagnostics</span>
          <div class="row">
            <button type="button" onclick={openLogs}>Open logs folder</button>
          </div>
        </div>

        {#if err}
          <p class="error">{err}</p>
        {/if}
      </div>
    {/if}

    <footer>
      <button type="button" class="ghost" onclick={onclose} disabled={saving}>Cancel</button>
      <button type="button" class="primary" onclick={save} disabled={loading || saving}>
        {saving ? 'Saving…' : 'Save'}
      </button>
    </footer>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 20;
    display: grid;
    place-items: center;
    padding: 20px;
    background: rgb(0 0 0 / 0.55);
  }

  .modal {
    display: flex;
    flex-direction: column;
    width: min(460px, 100%);
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    overflow: hidden;
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 16px 14px 20px;
    border-bottom: 1px solid var(--border);
  }

  h2 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
  }

  .body {
    display: flex;
    flex-direction: column;
    gap: 18px;
    padding: 20px;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .field-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  label,
  .field-label {
    font-size: 13px;
    font-weight: 600;
  }

  .val {
    font-variant-numeric: tabular-nums;
    color: var(--accent);
    font-weight: 600;
  }

  input[type='range'] {
    height: auto;
    padding: 0;
    background: transparent;
    border: none;
    accent-color: var(--accent);
    cursor: pointer;
  }

  .row {
    display: flex;
    gap: 8px;
  }

  .hint {
    font-size: 12px;
    color: var(--text-muted);
  }

  .muted {
    margin: 20px;
    color: var(--text-muted);
  }

  .error {
    margin: 0;
    font-size: 13px;
    color: var(--danger);
  }

  footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 12px 20px;
    border-top: 1px solid var(--border);
  }
</style>
