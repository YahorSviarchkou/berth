<!--
  The "more" menu of a compose group on the Containers screen: the actions
  that do not fit the header's one primary button, the project's scenarios,
  and Remove… last.
-->
<script lang="ts">
  import type { Project } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import type { Scenario } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
  import { dependencyGraph } from '../depgraph.svelte'
  import { href, router } from '../router.svelte'
  import { projectRunning, scenarioRunning, scenarios, stopsOthers } from '../scenarios.svelte'
  import Icon from './Icon.svelte'
  import Menu from './Menu.svelte'

  let {
    project,
    running,
    partial = false,
    busy,
    hideStopped = null,
    onhidestopped,
    onrestart,
    onremove,
  }: {
    project: Project
    // Containers of the group that run.
    running: number
    // A search or filter hides some of the group: Restart all says how many.
    partial?: boolean
    // An action on the group's containers is under way.
    busy: boolean
    // The group's stopped containers are folded away; null when there is
    // nothing to hide or show.
    hideStopped?: boolean | null
    onhidestopped?: () => void
    onrestart: () => void
    onremove: () => void
  } = $props()

  const items = $derived(scenarios.of(project.name))
  const runBusy = $derived(scenarios.busy(project.name))
  const active = $derived(scenarios.activeRun(project.name))

  function plural(n: number, word: string): string {
    return `${n} ${word}${n === 1 ? '' : 's'}`
  }

  // Runs fn and closes the menu, unless the item is disabled.
  function pick(disabled: boolean, close: () => void, fn: () => void) {
    if (disabled) return
    close()
    fn()
  }

  const upAllTitle = 'docker compose up -d: the services without a profile, and COMPOSE_PROFILES; stops nothing'

  function scenarioTitle(sc: Scenario): string {
    if (runBusy) return 'A run of this project is going'
    const what = (sc.services ?? []).join(', ')
    if (scenarioRunning(sc) && !stopsOthers(sc)) return `Up again (applies changes): ${what}`
    return sc.stopOthers ? `Stop the others, then up: ${what}` : `Up: ${what}`
  }
</script>

<!-- Opening re-reads the scenarios, so a file edited by hand shows. -->
<Menu
  label="More actions for {project.name}"
  busy={runBusy}
  busyTitle="A run of {project.name} is going"
  onopen={() => void scenarios.load()}
>
  {#snippet children(close)}
    {#if active}
      <button class="menu-item" onclick={() => pick(false, close, () => scenarios.show(active.id))}>
        <span class="lead"><Icon name="file" size={13} /></span>Show the running output
      </button>
      <div class="menu-sep"></div>
    {/if}

    <button
      class="menu-item"
      aria-disabled={running === 0 || busy}
      title={running === 0 ? 'Nothing in this project runs' : busy ? 'An action is under way' : undefined}
      onclick={() => pick(running === 0 || busy, close, onrestart)}
    >
      <span class="lead"><Icon name="restart" size={13} /></span>Restart all{partial && running > 0 ? ` ${running}` : ''}
    </button>
    <button
      class="menu-item"
      aria-disabled={runBusy}
      title={runBusy ? 'A run of this project is going' : upAllTitle}
      onclick={() => pick(runBusy, close, () => scenarios.upAll(project))}
    >
      <!-- Green only while it would start something. -->
      <span class="lead" class:start={!projectRunning(project.name)}><Icon name="play" size={13} /></span>Up all
    </button>
    <button
      class="menu-item"
      title="The logs of all its services in one view"
      onclick={() => pick(false, close, () => router.go(href.projectLogs(project.name, 'containers')))}
    >
      <span class="lead"><Icon name="list" size={13} /></span>Logs
    </button>
    <button class="menu-item" onclick={() => pick(false, close, () => dependencyGraph.open(project))}>
      <span class="lead"><Icon name="graph" size={13} /></span>Dependencies
    </button>
    {#if hideStopped !== null && onhidestopped}
      <button
        class="menu-item"
        title={hideStopped ? undefined : 'Fold the stopped containers into one row; nothing is removed'}
        onclick={() => pick(false, close, onhidestopped)}
      >
        <span class="lead"><Icon name={hideStopped ? 'eye' : 'eye-off'} size={13} /></span>{hideStopped ? 'Show stopped' : 'Hide stopped'}
      </button>
    {/if}

    <div class="menu-sep"></div>
    <div class="menu-head">Scenarios</div>
    {#each items as sc (sc.id)}
      <button class="menu-item" aria-disabled={runBusy} title={scenarioTitle(sc)} onclick={() => pick(runBusy, close, () => scenarios.up(sc))}>
        <span class="lead" class:start={!scenarioRunning(sc)}><Icon name="play" size={13} /></span>
        <span class="name">{sc.name}</span>
        {#if sc.stopOthers}<span class="badge grey tag">stops others</span>{/if}
        <span class="count">{plural((sc.services ?? []).length, 'service')}</span>
      </button>
    {/each}
    <button class="menu-item" onclick={() => pick(false, close, () => scenarios.create(project))}>
      <span class="lead"><Icon name="plus" size={13} /></span>New scenario…
    </button>
    <button class="menu-item" onclick={() => pick(false, close, () => router.go(href.projects))}>
      <span class="lead"></span>Manage scenarios
    </button>

    <div class="menu-sep"></div>
    <button
      class="menu-item danger"
      aria-disabled={busy}
      title={busy ? 'An action is under way' : undefined}
      onclick={() => pick(busy, close, onremove)}
    >
      <span class="lead"><Icon name="trash" size={13} /></span>Remove…
    </button>
  {/snippet}
</Menu>

<style>
  .lead {
    display: inline-flex;
    flex: none;
    width: 14px;
  }

  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tag {
    flex: none;
    padding: 0 6px;
    font-size: 11px;
  }

  .count {
    flex: none;
    color: var(--text-muted);
  }
</style>
