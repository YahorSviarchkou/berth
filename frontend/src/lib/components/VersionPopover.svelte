<!--
  The version in the status bar: a button that opens a popover with the
  last update check and Check for updates. The tray's Check for updates…
  opens it too, through the update store.
-->
<script lang="ts">
  import { tick } from 'svelte'
  import { relativeTime } from '../format'
  import { update } from '../update.svelte'
  import { winter } from '../winter.svelte'
  import Spinner from './Spinner.svelte'

  let { version }: { version: string } = $props()

  let root: HTMLDivElement | undefined = $state()
  let trigger: HTMLButtonElement | undefined = $state()
  let pop: HTMLDivElement | undefined = $state()

  const status = $derived(update.status)
  const offText = $derived.by(() => {
    switch (status?.disabled) {
      case 'dev':
        return 'Update checks are off in development builds.'
      case 'env':
        return 'Update checks are turned off by BERTH_NO_UPDATE_CHECK.'
      case 'no-config':
        return 'Update checks are off: there is no config folder to keep their state in.'
      default:
        return ''
    }
  })
  const lastChecked = $derived(status && status.lastCheck > 0 ? relativeTime(status.lastCheck) : 'never')
  const available = $derived(status?.available ?? null)

  function toggle() {
    if (update.popover) update.closePopover()
    else void update.openPopover()
  }

  function close(refocus: boolean) {
    update.closePopover()
    if (refocus) trigger?.focus()
  }

  $effect(() => {
    if (!update.popover) return
    void tick().then(() => pop?.focus())
    const away = (e: PointerEvent) => {
      if (root && !root.contains(e.target as Node)) close(false)
    }
    document.addEventListener('pointerdown', away)
    return () => document.removeEventListener('pointerdown', away)
  })

  function onkeydown(e: KeyboardEvent) {
    if (update.popover && e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      close(true)
    }
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="version" bind:this={root} {onkeydown}>
  <button
    bind:this={trigger}
    type="button"
    class="trigger"
    class:open={update.popover}
    aria-expanded={update.popover}
    aria-controls="version-popover"
    title="Version and updates"
    onclick={toggle}>Berth {version}</button
  >
  {#if update.popover}
    <div id="version-popover" class="pop" role="dialog" aria-label="Berth version" tabindex="-1" bind:this={pop}>
      <div class="head">Berth {status?.current ?? version}</div>
      {#if offText}
        <p class="muted">{offText}</p>
      {:else if status}
        <p class="muted">Last checked: {lastChecked}</p>
      {/if}

      {#if update.checking}
        <p class="line"><Spinner size={12} label="Checking" />Checking…</p>
      {:else if update.error}
        <p class="line error">{update.error}</p>
      {:else if available}
        <p class="line"><strong>Berth {available.version} is available</strong></p>
        <div class="actions">
          <button class="btn small primary" onclick={() => update.open()}>How to update</button>
          <button class="btn small" onclick={() => update.dismiss()}>Dismiss</button>
        </div>
      {:else if update.checked && status}
        <p class="line">Berth {status.current} is the latest version</p>
      {/if}

      <div class="foot">
        <button
          class="btn small"
          disabled={!status || !!status.disabled || update.checking}
          onclick={() => void update.check()}
        >
          {#if update.checking}<Spinner size={10} label="Checking" />{/if}Check for updates
        </button>
      </div>
      <label class="winter">
        <input
          type="checkbox"
          role="switch"
          class="switch"
          checked={winter.on}
          onchange={(e) => winter.set(e.currentTarget.checked)}
        />Winter look
      </label>
    </div>
  {/if}
</div>

<style>
  .version {
    position: relative;
    display: inline-flex;
  }

  .trigger {
    padding: 1px 6px;
    margin: 0 -6px;
    border: 1px solid transparent;
    border-radius: var(--radius-badge);
    background: transparent;
    color: inherit;
    font: inherit;
    cursor: pointer;
  }

  .trigger:hover,
  .trigger:focus-visible,
  .trigger.open {
    border-color: var(--border-control);
    background: var(--bg-button);
    color: var(--text-strong);
    outline: none;
  }

  .pop {
    position: absolute;
    left: -6px;
    bottom: calc(100% + 8px);
    z-index: 30;
    width: 280px;
    padding: 12px 14px;
    box-sizing: border-box;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-button);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
    color: var(--text);
    font-size: 12px;
    white-space: normal;
    outline: none;
  }

  .head {
    font-weight: 600;
    font-size: 13px;
    color: var(--text-strong);
  }

  p {
    margin: 6px 0 0;
  }

  .muted {
    color: var(--text-muted);
  }

  .line {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 10px;
  }

  .line strong {
    font-weight: 600;
    color: var(--text-strong);
  }

  .error {
    color: var(--error-text);
  }

  .actions {
    display: flex;
    gap: 8px;
    margin-top: 8px;
  }

  .foot {
    display: flex;
    margin-top: 12px;
    padding-top: 10px;
    border-top: 1px solid var(--border-control);
  }

  .winter {
    display: flex;
    align-items: center;
    gap: 8px;
    width: fit-content;
    margin-top: 10px;
    color: var(--text-secondary);
    cursor: pointer;
  }
</style>
