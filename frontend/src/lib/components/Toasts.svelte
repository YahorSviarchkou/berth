<script lang="ts">
  import { toasts } from '../ui.svelte'
</script>

<div class="toasts" aria-live="polite">
  {#each toasts.items as t (t.id)}
    <button class="toast {t.kind}" onclick={() => toasts.dismiss(t.id)}>{t.text}</button>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    right: 20px;
    bottom: 44px;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 8px;
    z-index: 10;
    pointer-events: none;
  }

  .toast {
    pointer-events: auto;
    max-width: 420px;
    padding: 9px 14px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-button);
    color: var(--text);
    font: 12px var(--font-sans);
    line-height: 1.5;
    text-align: left;
    overflow-wrap: anywhere;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.4);
    cursor: pointer;
  }

  .toast.warn {
    border-color: var(--amber);
    color: var(--warn-text);
  }

  .toast.error {
    border-color: var(--border-danger);
    background: var(--bg-danger);
    color: var(--error-text);
  }
</style>
