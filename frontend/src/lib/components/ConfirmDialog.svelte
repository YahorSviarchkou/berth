<script lang="ts">
  import { confirm } from '../ui.svelte'

  let dialog: HTMLDialogElement | undefined = $state()
  let acknowledged = $state(false)

  const req = $derived(confirm.current)

  $effect(() => {
    if (!dialog) return
    if (req && !dialog.open) {
      acknowledged = false
      dialog.showModal()
    } else if (!req && dialog.open) {
      dialog.close()
    }
  })
</script>

<dialog bind:this={dialog} oncancel={() => confirm.close(false)} aria-labelledby="confirm-title">
  {#if req}
    <h2 id="confirm-title">{req.title}</h2>
    {#if req.message}<p>{req.message}</p>{/if}
    <ul class="mono">
      {#each req.items as item, i (i)}
        <li>{item}</li>
      {/each}
    </ul>
    {#if req.warning}<p class="warning">{req.warning}</p>{/if}
    {#if req.acknowledge}
      <label class="ack"><input type="checkbox" bind:checked={acknowledged} />{req.acknowledge}</label>
    {/if}
    <div class="actions">
      <!-- svelte-ignore a11y_autofocus -->
      <button class="btn" autofocus onclick={() => confirm.close(false)}>Cancel</button>
      <button class="btn danger" disabled={!!req.acknowledge && !acknowledged} onclick={() => confirm.close(true)}>
        {req.confirmLabel}
      </button>
    </div>
  {/if}
</dialog>

<style>
  dialog {
    width: min(480px, calc(100vw - 48px));
    padding: 20px;
    border: 1px solid var(--border-table);
    border-radius: var(--radius-card);
    background: var(--bg-bar);
    color: var(--text);
    box-shadow: 0 16px 48px rgba(0, 0, 0, 0.5);
  }

  dialog::backdrop {
    background: rgba(0, 0, 0, 0.55);
  }

  h2 {
    margin: 0 0 8px;
    font-size: 15px;
    font-weight: 600;
  }

  p {
    margin: 0 0 10px;
    font-size: 13px;
    line-height: 1.5;
    color: var(--text-secondary);
  }

  ul {
    margin: 0 0 12px;
    padding: 8px 12px 8px 28px;
    max-height: 220px;
    overflow: auto;
    border: 1px solid var(--border);
    border-radius: var(--radius-control);
    background: var(--bg-code);
    font-size: 12px;
    line-height: 1.7;
    overflow-wrap: anywhere;
  }

  .warning {
    color: var(--warn-text);
  }

  .ack {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 12px;
    font-size: 13px;
    color: var(--text-secondary);
  }

  .ack input {
    accent-color: var(--accent);
  }

  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }

  .danger {
    background: var(--bg-danger);
    border-color: var(--border-danger);
    color: var(--error-text);
  }

  .danger:hover:not(:disabled) {
    background: #4a2529;
    color: #ffb1b1;
  }
</style>
