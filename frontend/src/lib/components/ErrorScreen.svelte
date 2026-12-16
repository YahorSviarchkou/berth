<script lang="ts">
  import Command from './Command.svelte'
  import Spinner from './Spinner.svelte'

  let { error, onretry }: { error: string; onretry: () => Promise<unknown> } = $props()

  let trying = $state(false)

  const noAccess = $derived(/permission denied/i.test(error))

  async function retry() {
    trying = true
    try {
      await onretry()
    } finally {
      trying = false
    }
  }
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
    <!-- Always there, so the card keeps its height while the error text changes between attempts. -->
    <p class="details mono">{error}</p>
    <div>
      <button class="btn retry" disabled={trying} aria-busy={trying} onclick={retry}>
        {#if trying}<Spinner label="Connecting" />Trying…{:else}Try again{/if}
      </button>
    </div>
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
    min-height: 4.5em; /* three lines */
    font-size: 11px;
    overflow-wrap: anywhere;
  }

  .retry {
    min-width: 96px;
    justify-content: center;
  }
</style>
