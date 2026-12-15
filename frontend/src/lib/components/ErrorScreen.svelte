<script lang="ts">
  import Command from './Command.svelte'

  let { error, onretry }: { error: string; onretry: () => void } = $props()

  const noAccess = $derived(/permission denied/i.test(error))
</script>

<div class="wrap">
  <section class="card panel">
    {#if noAccess}
      <h1>No access to the Docker socket</h1>
      <p>Your user may not talk to the Docker Engine. Add it to the <span class="mono">docker</span> group, then log out and back in.</p>
      <Command text="sudo usermod -aG docker $USER" size={13} />
    {:else}
      <h1>Docker is not running</h1>
      <p>Berth could not reach the Docker Engine. Start the service and Berth connects on its own.</p>
      <Command text="sudo systemctl start docker" size={13} />
    {/if}
    {#if error}<p class="details mono">{error}</p>{/if}
    <div><button class="btn" onclick={onretry}>Try again</button></div>
  </section>
</div>

<style>
  .wrap {
    display: flex;
    justify-content: center;
    padding: 80px 20px;
  }

  .panel {
    flex: 0 1 520px;
    gap: 12px;
    padding: 24px;
  }

  h1 {
    margin: 0;
    font-size: 20px;
    font-weight: 600;
  }

  p {
    margin: 0;
    font-size: 13px;
    line-height: 1.5;
    color: var(--text-muted);
  }

  .details {
    font-size: 11px;
    overflow-wrap: anywhere;
  }
</style>
