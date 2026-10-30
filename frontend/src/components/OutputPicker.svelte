<script lang="ts">
  import { PickFolder } from '../../wailsjs/go/main/App'

  let { folder = $bindable(), disabled = false }: { folder: string; disabled?: boolean } = $props()

  async function browse() {
    const picked = await PickFolder(folder)
    if (picked) folder = picked
  }
</script>

<section class="output">
  <span class="label">Save to</span>
  <div class="row">
    <input bind:value={folder} spellcheck="false" title={folder} {disabled} />
    <button onclick={browse} {disabled}>Browse…</button>
  </div>
</section>

<style>
  .output {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .row {
    display: flex;
    gap: 8px;
  }
</style>
