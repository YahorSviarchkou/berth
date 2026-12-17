<!--
  The "more" menu of a compose project on the Projects screen: what does
  not fit the header's one primary action (Up all).
-->
<script lang="ts">
  import type { Project } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import { dependencyGraph } from '../depgraph.svelte'
  import { docker } from '../docker.svelte'
  import { projects } from '../projects.svelte'
  import { scenarios } from '../scenarios.svelte'
  import Icon from './Icon.svelte'
  import Menu from './Menu.svelte'

  let { project, created }: { project: Project; created: boolean } = $props()

  const runBusy = $derived(scenarios.busy(project.name))
  const active = $derived(scenarios.activeRun(project.name))
  const count = $derived(scenarios.of(project.name).length)

  function pick(close: () => void, fn: () => void) {
    close()
    fn()
  }
</script>

<Menu
  label="More actions for {project.name}"
  busy={runBusy}
  busyTitle="A run of {project.name} is going"
  disabled={docker.connection === 'connected' ? '' : 'Docker is not connected'}
>
  {#snippet children(close)}
    {#if active}
      <button class="menu-item" onclick={() => pick(close, () => scenarios.show(active.id))}>
        <span class="lead"><Icon name="file" size={13} /></span>Show the running output
      </button>
      <div class="menu-sep"></div>
    {/if}
    <button class="menu-item" onclick={() => pick(close, () => scenarios.create(project))}>
      <span class="lead"><Icon name="plus" size={13} /></span>New scenario…
    </button>
    <button class="menu-item" onclick={() => pick(close, () => dependencyGraph.open(project))}>
      <span class="lead"><Icon name="graph" size={13} /></span>Dependencies
    </button>
    {#if created}
      <button class="menu-item" onclick={() => pick(close, () => projects.showInContainers(project.name))}>
        <span class="lead"></span>Show in Containers
      </button>
    {/if}
    {#if count > 0}
      <div class="menu-sep"></div>
      <button
        class="menu-item danger"
        aria-disabled={runBusy}
        title={runBusy ? 'A run of this project is going' : 'Delete its scenarios from Berth; containers are not touched'}
        onclick={() => !runBusy && pick(close, () => scenarios.removeAll(project))}
      >
        <span class="lead"><Icon name="trash" size={13} /></span>Delete all scenarios…
      </button>
    {/if}
  {/snippet}
</Menu>

<style>
  .lead {
    display: inline-flex;
    flex: none;
    width: 14px;
  }
</style>
