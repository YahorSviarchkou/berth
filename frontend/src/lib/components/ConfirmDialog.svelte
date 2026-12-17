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

<dialog class="confirm" bind:this={dialog} oncancel={() => confirm.close(false)} aria-labelledby="confirm-title">
  {#if req}
    <h2 id="confirm-title">{req.title}</h2>
    {#if req.message}<p>{req.message}</p>{/if}
    {#if req.items.length > 0}
      <ul class="mono">
        {#each req.items as item, i (i)}
          <li>{item}</li>
        {/each}
      </ul>
    {/if}
    {#if req.warning}<p class="warning">{req.warning}</p>{/if}
    {#if req.acknowledge}
      <label class="ack"><input type="checkbox" bind:checked={acknowledged} />{req.acknowledge}</label>
    {/if}
    <div class="actions">
      <!-- svelte-ignore a11y_autofocus -->
      <button class="btn" autofocus onclick={() => confirm.close(false)}>Cancel</button>
      <button class="btn {req.tone ?? 'danger'}" disabled={!!req.acknowledge && !acknowledged} onclick={() => confirm.close(true)}>
        {req.confirmLabel}
      </button>
    </div>
  {/if}
</dialog>
