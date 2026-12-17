<script lang="ts">
  import { update } from '../update.svelte'
</script>

<!-- Stays until one of its buttons is used; the footer chip keeps the
     notice either way. The version popover, which offers the same, hides it
     while open. -->
{#if update.toast && update.notice && !update.popover}
  <div class="update" role="status">
    <span>Berth {update.notice.version} is available</span>
    <button class="btn small primary" onclick={() => update.open()}>How to update</button>
    <button class="btn small" onclick={() => update.dismiss()}>Dismiss</button>
  </div>
{/if}

<style>
  .update {
    position: fixed;
    left: 20px;
    bottom: 44px;
    z-index: 10;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 8px 8px 14px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-button);
    color: var(--text);
    font-size: 12px;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.4);
  }

  .update span {
    margin-right: 6px;
  }
</style>
