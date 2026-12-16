<script lang="ts">
  import { update } from '../update.svelte'
</script>

{#if update.notice}
  <button
    type="button"
    class="chip"
    title="Berth {update.notice.version} is available: open how to update"
    onclick={() => update.open()}>Update: {update.notice.version}</button
  >
{/if}

<style>
  .chip {
    padding: 1px 8px;
    border: 1px solid transparent;
    border-radius: var(--radius-badge);
    background: var(--badge-blue-bg);
    color: var(--badge-blue);
    font: 500 11px var(--font-sans);
    line-height: 16px;
    cursor: pointer;
  }

  .chip:hover {
    border-color: var(--accent);
    color: var(--text-strong);
  }
</style>
