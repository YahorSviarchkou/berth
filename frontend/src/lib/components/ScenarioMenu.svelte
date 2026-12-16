<!--
  Quick access to the scenarios of one compose project from its group
  header: Up a scenario, or start a new one.
-->
<script lang="ts">
  import type { Project } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import type { Scenario } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
  import { href } from '../router.svelte'
  import { scenarios } from '../scenarios.svelte'
  import Icon from './Icon.svelte'

  let { project }: { project: Project } = $props()

  let open = $state(false)
  let root: HTMLDivElement | undefined = $state()

  const items = $derived(scenarios.of(project.name))
  const busy = $derived(scenarios.busy(project.name))

  $effect(() => {
    if (!open) return
    const away = (e: Event) => {
      if (root && !root.contains(e.target as Node)) open = false
    }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') open = false
    }
    document.addEventListener('pointerdown', away)
    document.addEventListener('keydown', key)
    return () => {
      document.removeEventListener('pointerdown', away)
      document.removeEventListener('keydown', key)
    }
  })

  function up(sc: Scenario) {
    open = false
    void scenarios.up(sc)
  }

  function create() {
    open = false
    scenarios.create(project)
  }
</script>

<div class="menu" bind:this={root}>
  <button class="btn" aria-haspopup="menu" aria-expanded={open} onclick={() => (open = !open)}>
    Scenarios{items.length > 0 ? ` ${items.length}` : ''}<Icon name="caret" size={14} />
  </button>
  {#if open}
    <div class="pop" role="menu">
      {#each items as sc (sc.id)}
        <button
          class="item"
          role="menuitem"
          disabled={busy}
          title={busy ? 'A scenario of this project is running' : `Up: ${(sc.services ?? []).join(', ')}`}
          onclick={() => up(sc)}
        >
          <span class="play"><Icon name="play" size={13} /></span>
          <span class="name">{sc.name}</span>
          <span class="count">{(sc.services ?? []).length}</span>
        </button>
      {/each}
      {#if items.length > 0}<div class="sep"></div>{/if}
      <button class="item" role="menuitem" onclick={create}>
        <span class="play"><Icon name="plus" size={13} /></span>New scenario…
      </button>
      {#if items.length > 0}
        <a class="item" role="menuitem" href={href.scenarios} onclick={() => (open = false)}>
          <span class="play"></span>Manage scenarios
        </a>
      {/if}
    </div>
  {/if}
</div>

<style>
  .menu {
    position: relative;
  }

  .pop {
    position: absolute;
    right: 0;
    top: calc(100% + 4px);
    z-index: 5;
    min-width: 220px;
    max-width: 320px;
    padding: 4px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-button);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.4);
  }

  .item {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 6px 8px;
    border: 0;
    border-radius: var(--radius-small);
    background: transparent;
    color: var(--text-button);
    font: 12px var(--font-sans);
    text-align: left;
    cursor: pointer;
    box-sizing: border-box;
  }

  .item:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-strong);
    text-decoration: none;
  }

  .item:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .play {
    display: inline-flex;
    width: 14px;
    color: var(--green);
  }

  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .count {
    color: var(--text-muted);
  }

  .sep {
    height: 1px;
    margin: 4px 0;
    background: var(--border-control);
  }
</style>
