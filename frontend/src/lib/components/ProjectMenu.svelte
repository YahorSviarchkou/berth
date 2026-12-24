<!--
  The "more" menu of a compose project on the Projects screen: what does
  not fit the header's one primary action (Up all).
-->
<script lang="ts">
  import type { Project } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import { dependencyGraph } from '../depgraph.svelte'
  import { docker } from '../docker.svelte'
  import { projects } from '../projects.svelte'
  import { href, router } from '../router.svelte'
  import { scenarioRunning, scenarios, stopsOthers } from '../scenarios.svelte'
  import Icon from './Icon.svelte'
  import Menu from './Menu.svelte'

  // upAllInMenu: the project runs whole, so the card's primary is Stop all
  // and Up all, which would only apply changes, is offered here.
  let { project, created, upAllInMenu = false }: { project: Project; created: boolean; upAllInMenu?: boolean } = $props()

  const runBusy = $derived(scenarios.busy(project.name))
  const active = $derived(scenarios.activeRun(project.name))
  const items = $derived(scenarios.of(project.name))
  // Scenarios whose row offers Restart instead of Up.
  const upAgain = $derived(items.filter((sc) => scenarioRunning(sc) && !stopsOthers(sc)))
  const opened = $derived(projects.isOpened(project.name))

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
    {#if upAllInMenu}
      <button
        class="menu-item"
        aria-disabled={runBusy}
        title={runBusy ? 'A run of this project is going' : 'docker compose up -d: recreates what changed in the compose files; stops nothing'}
        onclick={() => !runBusy && pick(close, () => scenarios.upAll(project))}
      >
        <span class="lead"><Icon name="play" size={13} /></span>Up all (applies changes)
      </button>
    {/if}
    {#each upAgain as sc (sc.id)}
      <button
        class="menu-item"
        aria-disabled={runBusy}
        title={runBusy ? 'A run of this project is going' : `Recreates what changed in the compose files: ${(sc.services ?? []).join(', ')}`}
        onclick={() => !runBusy && pick(close, () => scenarios.up(sc))}
      >
        <span class="lead"><Icon name="play" size={13} /></span>
        <span class="name">Up {sc.name}</span>
        <span class="suffix">(applies changes)</span>
      </button>
    {/each}
    <button class="menu-item" onclick={() => pick(close, () => scenarios.create(project))}>
      <span class="lead"><Icon name="plus" size={13} /></span>New scenario…
    </button>
    {#if created}
      <button
        class="menu-item"
        title="The logs of all its services in one view"
        onclick={() => pick(close, () => router.go(href.projectLogs(project.name, 'projects')))}
      >
        <span class="lead"><Icon name="list" size={13} /></span>Logs
      </button>
    {/if}
    <button class="menu-item" onclick={() => pick(close, () => dependencyGraph.open(project))}>
      <span class="lead"><Icon name="graph" size={13} /></span>Dependencies
    </button>
    {#if created}
      <button class="menu-item" onclick={() => pick(close, () => projects.showInContainers(project.name))}>
        <span class="lead"></span>Show in Containers
      </button>
    {/if}
    {#if items.length > 0 || opened}
      <div class="menu-sep"></div>
    {/if}
    {#if items.length > 0}
      <button
        class="menu-item danger"
        aria-disabled={runBusy}
        title={runBusy ? 'A run of this project is going' : 'Delete its scenarios from Berth; containers are not touched'}
        onclick={() => !runBusy && pick(close, () => scenarios.removeAll(project, opened))}
      >
        <span class="lead"><Icon name="trash" size={13} /></span>Delete all scenarios…
      </button>
    {/if}
    {#if opened}
      <button
        class="menu-item danger"
        aria-disabled={runBusy}
        title={runBusy
          ? 'A run of this project is going'
          : `Forget the project${items.length > 0 ? ' and its scenarios' : ''} in Berth; containers are not touched`}
        onclick={() => !runBusy && pick(close, () => projects.forget(project))}
      >
        <span class="lead"><Icon name="close" size={13} /></span>Remove from Projects…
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

  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .suffix {
    flex: none;
  }
</style>
