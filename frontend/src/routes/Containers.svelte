<script lang="ts">
  import { SvelteSet } from 'svelte/reactivity'
  import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { Group } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import type { Container, ProjectResources } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
  import { removeContainer, removeStopped } from '../lib/actions'
  import { collapsed } from '../lib/collapsed.svelte'
  import FilterChips from '../lib/components/FilterChips.svelte'
  import Icon from '../lib/components/Icon.svelte'
  import PortLinks from '../lib/components/PortLinks.svelte'
  import RemoveProjectDialog, { type RemoveProjectChoice } from '../lib/components/RemoveProjectDialog.svelte'
  import AppMenu from '../lib/components/AppMenu.svelte'
  import GroupMenu from '../lib/components/GroupMenu.svelte'
  import SearchBox from '../lib/components/SearchBox.svelte'
  import StatusDot from '../lib/components/StatusDot.svelte'
  import VirtualRows from '../lib/components/VirtualRows.svelte'
  import { isRunning, isStopped, listStatus, publishedPorts, stateTone } from '../lib/containers'
  import { docker } from '../lib/docker.svelte'
  import { abbreviateHome, formatBytes, formatPercent, relativeTo } from '../lib/format'
  import { projects } from '../lib/projects.svelte'
  import { href, router } from '../lib/router.svelte'
  import { attempt, copyText, toasts } from '../lib/ui.svelte'

  type Filter = 'all' | 'running' | 'stopped'

  let filter: Filter = $state('all')
  let query = $state('')
  const busy = new SvelteSet<string>()

  // The list stats refresh runs only while this screen is visible.
  $effect(() => {
    void attempt(() => App.WatchListStats(true))
    const off = docker.onResume(() => void attempt(() => App.WatchListStats(true)))
    return () => {
      off()
      void App.WatchListStats(false).catch(() => {})
    }
  })

  const chips = $derived([
    { key: 'all' as const, label: 'All', count: docker.containers.length },
    { key: 'running' as const, label: 'Running', count: docker.runningCount },
    { key: 'stopped' as const, label: 'Stopped', count: docker.stoppedCount },
  ])

  function matches(c: Container): boolean {
    if (filter === 'running' && !isRunning(c.state)) return false
    if (filter === 'stopped' && isRunning(c.state)) return false
    const q = query.trim().toLowerCase()
    if (!q) return true
    return (
      c.name.toLowerCase().includes(q) ||
      c.image.toLowerCase().includes(q) ||
      publishedPorts(c.ports).some((p) => p.text.includes(q))
    )
  }

  const groups = $derived(
    docker.groups.items
      .map((g) => ({ group: g, rows: (g.containers ?? []).filter(matches) }))
      .filter((g) => g.rows.length > 0),
  )

  const stopped = $derived(docker.containers.filter((c) => isStopped(c.state)))

  // A search shows every matching group open and leaves the saved state alone.
  const searching = $derived(query.trim() !== '')
  const anyExpanded = $derived(groups.some(({ group }) => !collapsed.has(groupKey(group))))

  function groupKey(g: Group): string {
    return g.standalone ? '\u0000standalone' : g.project.name
  }

  function isCollapsed(g: Group): boolean {
    return !searching && collapsed.has(groupKey(g))
  }

  function setCollapsed(gs: Group[], value: boolean) {
    collapsed.set(gs.map(groupKey), value, docker.groups.items.map(groupKey))
  }

  // Totals of the group's running containers from the list stats; null until
  // a round of stats has arrived for any of them.
  function usage(g: Group): { cpu: number; mem: number } | null {
    let cpu = 0
    let mem = 0
    let seen = false
    for (const c of g.containers ?? []) {
      const s = isRunning(c.state) ? docker.listStats[c.id] : undefined
      if (!s) continue
      cpu += s.cpuPercent
      mem += s.memUsage
      seen = true
    }
    return seen ? { cpu, mem } : null
  }

  function runningIn(g: Group): Container[] {
    return (g.containers ?? []).filter((c) => isRunning(c.state))
  }

  function busyIn(g: Group): boolean {
    return (g.containers ?? []).some((c) => busy.has(c.id))
  }

  async function act(ids: string[], call: () => Promise<unknown>) {
    for (const id of ids) busy.add(id)
    await attempt(call)
    for (const id of ids) busy.delete(id)
  }

  // What the remove dialog shows: a snapshot, and exactly what gets removed.
  let removing: ProjectResources | null = $state(null)

  async function askRemove(g: Group) {
    try {
      removing = await App.ProjectResources(g.project.name)
    } catch (err) {
      toasts.error(err)
    }
  }

  async function removeProject(choice: RemoveProjectChoice | null) {
    removing = null
    if (!choice) return
    await act(choice.containerIds, () => App.RemoveProject(choice.containerIds, choice.networkIds, choice.volumeNames))
  }

  function openRow(e: MouseEvent, c: Container) {
    if ((e.target as HTMLElement).closest('button, a')) return
    router.go(href.container(c.id))
  }
</script>

<div class="toolbar">
  <SearchBox bind:value={query} placeholder="Search by name, image or port" label="Search containers" />
  <FilterChips options={chips} bind:value={filter} label="Filter by state" />
  <button
    class="btn"
    disabled={searching || groups.length === 0}
    title={searching ? 'Clear the search to collapse groups' : undefined}
    onclick={() => setCollapsed(groups.map((g) => g.group), anyExpanded)}
  >
    {anyExpanded ? 'Collapse all' : 'Expand all'}
  </button>
  <div class="grow"></div>
  <button class="btn" disabled={stopped.length === 0} onclick={() => removeStopped(stopped)}>
    <Icon name="trash" size={14} />Remove stopped
  </button>
</div>

<main>
  {#if docker.groups.error}
    <div class="load-error">Could not load containers: {docker.groups.error}</div>
  {/if}

  {#if docker.groups.loaded && groups.length === 0}
    <div class="empty">
      {docker.containers.length === 0 ? 'No containers yet.' : 'No containers match the filter.'}
    </div>
  {/if}

  {#each groups as { group, rows } (groupKey(group))}
    {@const app = group.app ? projects.appById(group.app) : undefined}
    <!-- A Dockerfile app has no compose file; its Dockerfile stands in. -->
    {@const files = group.app ? (app ? [app.dockerfile] : []) : (group.project.configFiles ?? [])}
    {@const running = runningIn(group)}
    {@const startable = (group.containers ?? []).filter((c) => isStopped(c.state))}
    <!-- The group actions take the whole project; say how many when a search or filter hides some of it. -->
    {@const partial = rows.length < (group.containers ?? []).length}
    {@const name = group.standalone ? 'Standalone' : group.project.name}
    {@const folded = isCollapsed(group)}
    {@const use = folded ? usage(group) : null}
    <section data-group={group.standalone ? undefined : group.project.name}>
      <div class="group-head" class:folded>
        <div class="titles">
          <div class="title-line">
            <button
              class="toggle"
              aria-expanded={!folded}
              aria-label="{folded ? 'Expand' : 'Collapse'} {name}"
              title={searching ? 'Clear the search to collapse groups' : undefined}
              disabled={searching}
              onclick={() => setCollapsed([group], !folded)}
            >
              <span class="chevron"><Icon name="chevron" size={14} /></span>
              <span class="group-name">{name}</span>
            </button>
            {#if group.standalone}
              <span class="muted small">{rows.length} {rows.length === 1 ? 'container' : 'containers'}</span>
            {:else}
              <span class="muted small">
                {#if group.app}<span class="badge blue kind" title="Built from a Dockerfile by Berth">Dockerfile</span>{:else}compose ·{/if}
                {running.length} of {(group.containers ?? []).length} running
              </span>
            {/if}
            {#if use}
              <span class="usage mono small" title="CPU and memory of the running containers">
                CPU {formatPercent(use.cpu)} · {formatBytes(use.mem)}
              </span>
            {/if}
          </div>
          {#if !group.standalone && (files.length > 0 || group.project.workingDir)}
            <div class="files">
              <Icon name="file" size={13} />
              {#if files.length > 0}
                {#each files as f, i (f)}
                  {#if i > 0}<span>+</span>{/if}
                  <span class="mono path" title={f}>
                    {i === 0 ? abbreviateHome(f) : abbreviateHome(relativeTo(group.project.workingDir, f))}
                  </span>
                {/each}
                {@const what = group.app ? 'Dockerfile path' : 'compose file path'}
                <button class="sib" aria-label="Copy {what}" title="Copy {what}" onclick={() => copyText(files.join(' '))}>
                  <Icon name="copy" size={13} />
                </button>
              {:else}
                <span class="mono path">{abbreviateHome(group.project.workingDir)}</span>
              {/if}
              {#if group.project.workingDir}
                <button
                  class="sib"
                  aria-label="Open project folder"
                  title="Open project folder"
                  onclick={() => attempt(() => App.OpenFolder(group.project.workingDir))}
                >
                  <Icon name="folder" size={13} />
                </button>
              {/if}
            </div>
          {/if}
        </div>
        {#if !group.standalone}
          <!-- One primary action that follows the state; the rest is in the menu. -->
          <div class="group-actions">
            {#if running.length > 0}
              <button
                class="btn"
                disabled={busyIn(group)}
                onclick={() => act(running.map((c) => c.id), () => App.StopContainers(running.map((c) => c.id)))}
              >
                <Icon name="stop" size={14} />Stop all{partial ? ` ${running.length}` : ''}
              </button>
            {:else}
              <button
                class="btn"
                disabled={startable.length === 0 || busyIn(group)}
                onclick={() => act(startable.map((c) => c.id), () => App.StartContainers(startable.map((c) => c.id)))}
              >
                <Icon name="play" size={14} />Start all{partial ? ` ${startable.length}` : ''}
              </button>
            {/if}
            {#if group.app}
              <AppMenu
                name={group.project.name}
                {app}
                created={true}
                running={running.length}
                {partial}
                busy={busyIn(group)}
                onrestart={() => act(running.map((c) => c.id), () => App.RestartContainers(running.map((c) => c.id)))}
                onremove={() => askRemove(group)}
              />
            {:else}
              <GroupMenu
                project={group.project}
                running={running.length}
                {partial}
                busy={busyIn(group)}
                onrestart={() => act(running.map((c) => c.id), () => App.RestartContainers(running.map((c) => c.id)))}
                onremove={() => askRemove(group)}
              />
            {/if}
          </div>
        {/if}
      </div>

      {#if !folded}
        <div class="scroll-x">
          <table class="t">
            <thead>
              <tr>
                <th scope="col" style:width="21%">Name</th>
                <th scope="col" style:width="25%">Image</th>
                <th scope="col" style:width="16%">Status</th>
                <th scope="col" style:width="11%">Ports</th>
                <th scope="col" style:width="7%">CPU</th>
                <th scope="col" style:width="8%">Memory</th>
                <th scope="col" style:width="12%" class="right">Actions</th>
              </tr>
            </thead>
            <tbody>
              <VirtualRows items={rows} key={(c) => c.id} rowHeight={53} colspan={7}>
                {#snippet row(c: Container)}
                  {@const off = isStopped(c.state)}
                  {@const ports = publishedPorts(c.ports)}
                  {@const s = off ? undefined : docker.listStats[c.id]}
                  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
                  <tr class="row" class:off onclick={(e) => openRow(e, c)}>
                    <th scope="row" class="ellipsis"><a class="name" href={href.container(c.id)} title={c.name}>{c.name}</a></th>
                    <td class="mono ellipsis image" title={c.image}>{c.image}</td>
                    <td class="ellipsis" title={c.status}>
                      <span class="status"><StatusDot tone={stateTone(c.state)} />{listStatus(c.state, c.status, docker.sinceLoad)}</span>
                    </td>
                    <td class="mono ellipsis" title={ports.map((p) => p.text).join(', ')}>
                      {#if ports.length > 0}<PortLinks {ports} />{:else}<span class="muted">—</span>{/if}
                    </td>
                    <td class="mono">{#if s}{formatPercent(s.cpuPercent)}{:else}<span class="muted">—</span>{/if}</td>
                    <td class="mono">{#if s}{formatBytes(s.memUsage)}{:else}<span class="muted">—</span>{/if}</td>
                    <td class="right">
                      {#if off}
                        <button class="ib start" aria-label="Start" title="Start" disabled={busy.has(c.id)} onclick={() => act([c.id], () => App.StartContainer(c.id))}>
                          <Icon name="play" />
                        </button>
                      {:else}
                        <button class="ib" aria-label="Restart" title="Restart" disabled={busy.has(c.id)} onclick={() => act([c.id], () => App.RestartContainer(c.id))}>
                          <Icon name="restart" />
                        </button>
                        <button class="ib" aria-label="Stop" title="Stop" disabled={busy.has(c.id)} onclick={() => act([c.id], () => App.StopContainer(c.id))}>
                          <Icon name="stop" />
                        </button>
                      {/if}
                      <button class="ib del" aria-label="Remove" title="Remove" disabled={busy.has(c.id)} onclick={() => removeContainer(c)}>
                        <Icon name="trash" />
                      </button>
                    </td>
                  </tr>
                {/snippet}
              </VirtualRows>
            </tbody>
          </table>
        </div>
      {/if}
    </section>
  {/each}
</main>

{#if removing}
  <RemoveProjectDialog res={removing} onclose={removeProject} />
{/if}

<style>
  main {
    display: flex;
    flex-direction: column;
    gap: 20px;
    padding: 0 20px 20px;
  }

  .group-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    margin-bottom: 8px;
  }

  .group-head.folded {
    margin-bottom: 0;
  }

  .titles {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }

  .title-line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
  }

  .toggle {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-left: -4px;
    padding: 2px 6px 2px 2px;
    border: 0;
    border-radius: var(--radius-small);
    background: transparent;
    color: var(--text);
    cursor: pointer;
  }

  .toggle:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-strong);
  }

  .toggle:disabled {
    cursor: default;
  }

  .chevron {
    display: inline-flex;
    color: var(--text-muted);
    transition: transform 120ms ease;
  }

  .toggle[aria-expanded='true'] .chevron {
    transform: rotate(90deg);
  }

  .toggle:disabled .chevron {
    opacity: 0.45;
  }

  @media (prefers-reduced-motion: reduce) {
    .chevron {
      transition: none;
    }
  }

  .group-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-left: auto;
  }

  .usage {
    margin-left: auto;
    color: var(--text-secondary);
  }

  .group-name {
    font-weight: 600;
    font-size: 14px;
  }

  .small {
    font-size: 12px;
  }

  .kind {
    padding: 0 6px;
    font-size: 11px;
  }

  .files {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .files .path {
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }

  .scroll-x {
    overflow-x: auto;
  }

  .t {
    min-width: 860px;
  }

  .row {
    height: 53px;
    cursor: pointer;
  }

  .row .name {
    color: inherit;
  }

  .image {
    color: var(--text-secondary);
  }

  .row.off th,
  .row.off td {
    color: var(--text-muted);
  }

  .status {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
</style>
