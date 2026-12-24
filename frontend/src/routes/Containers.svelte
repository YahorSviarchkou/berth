<script lang="ts">
  import { tick } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { Group } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import type { Container, ProjectResources } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
  import { removeContainer, removeStopped } from '../lib/actions'
  import { collapsed, hiddenStopped } from '../lib/collapsed.svelte'
  import FilterChips from '../lib/components/FilterChips.svelte'
  import Icon from '../lib/components/Icon.svelte'
  import PortLinks from '../lib/components/PortLinks.svelte'
  import RemoveProjectDialog, { type RemoveProjectChoice } from '../lib/components/RemoveProjectDialog.svelte'
  import AppMenu from '../lib/components/AppMenu.svelte'
  import GroupHeader from '../lib/components/GroupHeader.svelte'
  import GroupMenu from '../lib/components/GroupMenu.svelte'
  import SearchBox from '../lib/components/SearchBox.svelte'
  import StatusDot from '../lib/components/StatusDot.svelte'
  import VirtualRows from '../lib/components/VirtualRows.svelte'
  import {
    countIssues,
    isRunning,
    isStopped,
    listIssue,
    listStatus,
    listStatusTitle,
    publishedPorts,
    stateTone,
  } from '../lib/containers'
  import { docker } from '../lib/docker.svelte'
  import { formatBytes } from '../lib/format'
  import { projects } from '../lib/projects.svelte'
  import { href, router } from '../lib/router.svelte'
  import { attempt, toasts } from '../lib/ui.svelte'
  import { cpuText, cpuTitle, memTitle, totalUsage, type Total } from '../lib/usage'

  type Filter = 'all' | 'running' | 'stopped'

  let filter: Filter = $state('all')
  let query = $state('')
  const busy = new SvelteSet<string>()

  // Show in Containers from the Projects screen, or a notification: the
  // group comes into view once the list has drawn it. A search or a filter
  // that leaves the group out is cleared.
  $effect(() => {
    const name = projects.scrollTo
    if (!name || docker.groups.items.length === 0) return
    if (!groups.some(({ group }) => !group.standalone && group.project.name === name)) {
      query = ''
      filter = 'all'
    }
    void tick().then(() => {
      document.querySelector(`[data-group="${CSS.escape(name)}"]`)?.scrollIntoView({ block: 'start' })
      projects.scrollTo = null
    })
  })

  // The list stats refresh runs only while this screen is visible.
  $effect(() => {
    const show = () => {
      docker.agesNow()
      void attempt(() => App.WatchListStats(true))
    }
    show()
    const off = docker.onResume(show)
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

  // Only a compose group's menu can fold its stopped containers away.
  function canHide(g: Group): boolean {
    return !g.standalone && !g.app
  }

  function setHidden(g: Group, value: boolean) {
    hiddenStopped.set([groupKey(g)], value, docker.groups.items.map(groupKey))
  }

  // Hiding only shapes the whole list: a filter or a search asks for
  // particular containers, so it shows every match.
  // The Stopped filter counts everything that is not running, so that the two
  // counts add up; paused and restarting containers are in it, but are not
  // folded away here.
  function hides(g: Group, c: Container): boolean {
    return filter === 'all' && !searching && canHide(g) && isStopped(c.state) && hiddenStopped.has(groupKey(g))
  }

  // The button goes away with its row; the first container it brings back
  // takes the focus.
  async function showStopped(g: Group, first: string) {
    setHidden(g, false)
    await tick()
    document.querySelector<HTMLElement>(`tr[data-id="${CSS.escape(first)}"] .name`)?.focus()
  }

  // Totals of the group's running containers from the list stats; null until
  // a round of stats has arrived for any of them.
  function usage(g: Group): Total | null {
    const samples = runningIn(g).flatMap((c) => docker.listStats[c.id] ?? [])
    return samples.length > 0 ? totalUsage(samples) : null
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

{#snippet amount(text: string, near: boolean)}
  {#if near}<span class="near-limit">{text}<span class="sr-only">, near its limit</span></span>{:else}{text}{/if}
{/snippet}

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
  <button class="btn del" disabled={stopped.length === 0} onclick={() => removeStopped(stopped)}>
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
    {@const hidden = rows.filter((c) => hides(group, c))}
    {@const hiding = canHide(group) && hiddenStopped.has(groupKey(group))}
    {@const use = folded ? usage(group) : null}
    <section data-group={group.standalone ? undefined : group.project.name}>
      <GroupHeader
        {name}
        kind={group.standalone ? 'none' : group.app ? 'dockerfile' : 'compose'}
        state={group.standalone
          ? `${rows.length} ${rows.length === 1 ? 'container' : 'containers'}`
          : `${running.length} of ${(group.containers ?? []).length} running`}
        issues={countIssues(group.standalone ? rows : (group.containers ?? []))}
        files={group.standalone ? [] : files}
        workingDir={group.standalone ? '' : group.project.workingDir}
        collapse={{
          folded,
          disabled: searching,
          title: searching ? 'Clear the search to collapse groups' : undefined,
          ontoggle: () => setCollapsed([group], !folded),
        }}
      >
        {#snippet extra()}
          {#if use}
            <span class="usage mono small" title="CPU and memory of the running containers; CPU against all cores of the machine">
              CPU {cpuText(use.cpu, use.cpuMax)} · {formatBytes(use.mem)}
            </span>
          {/if}
        {/snippet}
        {#snippet actions()}
          {#if !group.standalone}
            {#if running.length > 0}
              <button
                class="btn stop"
                disabled={busyIn(group)}
                onclick={() => act(running.map((c) => c.id), () => App.StopContainers(running.map((c) => c.id)))}
              >
                <Icon name="stop" size={14} />Stop all{partial ? ` ${running.length}` : ''}
              </button>
            {:else}
              <button
                class="btn start"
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
                hideStopped={hiding || startable.length > 0 ? hiding : null}
                onhidestopped={() => setHidden(group, !hiding)}
                onrestart={() => act(running.map((c) => c.id), () => App.RestartContainers(running.map((c) => c.id)))}
                onremove={() => askRemove(group)}
              />
            {/if}
          {/if}
        {/snippet}
      </GroupHeader>

      {#if !folded}
        <div class="scroll-x">
          <table class="t">
            <thead>
              <tr>
                <!-- Numbers, buttons and the status keep their size, so those columns are fixed; the image takes what
                     is left. The status holds "Running · 11mo · unhealthy". -->
                <th scope="col" style:width="20%">Name</th>
                <th scope="col">Image</th>
                <th scope="col" style:width="196px">Status</th>
                <th scope="col" style:width="10%">Ports</th>
                <th scope="col" style:width="126px" title="Percent of one core / the most the container can use">CPU</th>
                <th scope="col" style:width="80px">Memory</th>
                <th scope="col" style:width="128px" class="right">Actions</th>
              </tr>
            </thead>
            <tbody>
              <VirtualRows items={hidden.length > 0 ? rows.filter((c) => !hides(group, c)) : rows} key={(c) => c.id} rowHeight={53} colspan={7}>
                {#snippet row(c: Container)}
                  {@const off = isStopped(c.state)}
                  {@const ports = publishedPorts(c.ports)}
                  {@const issue = listIssue(c)}
                  {@const status = listStatus(c.state, c.status, docker.sinceLoad)}
                  {@const s = off ? undefined : docker.listStats[c.id]}
                  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
                  <tr class="row" class:off data-id={c.id} onclick={(e) => openRow(e, c)}>
                    <th scope="row" class="ellipsis"><a class="name" href={href.container(c.id)} title={c.name}>{c.name}</a></th>
                    <td class="mono ellipsis image" title={c.image}>{c.image}</td>
                    <td class="ellipsis" title={listStatusTitle(c, status)}>
                      <span class="status">
                        <StatusDot tone={stateTone(c.state, issue)} />
                        <span class="ellipsis" class:failed-text={issue === 'failed'}
                          >{status}{#if issue === 'failed'}<span class="sr-only">, failed</span>{/if}</span
                        >{#if issue === 'unhealthy'}<span class="mark">· <span class="unhealthy-text">unhealthy</span></span>{/if}
                      </span>
                    </td>
                    <td class="mono ellipsis" title={ports.map((p) => p.text).join(', ')}>
                      {#if ports.length > 0}<PortLinks {ports} />{:else}<span class="muted">—</span>{/if}
                    </td>
                    <td class="mono num" title={s ? cpuTitle(s) : undefined}>
                      {#if s}{@render amount(cpuText(s.cpuPercent, s.cpuMax), s.cpuNear)}{:else}<span class="muted">—</span>{/if}
                    </td>
                    <td class="mono num" title={s ? memTitle(s) : undefined}>
                      {#if s}{@render amount(formatBytes(s.memUsage), s.memNear)}{:else}<span class="muted">—</span>{/if}
                    </td>
                    <td class="right">
                      {#if off}
                        <button class="ib start" aria-label="Start" title="Start" disabled={busy.has(c.id)} onclick={() => act([c.id], () => App.StartContainer(c.id))}>
                          <Icon name="play" />
                        </button>
                      {:else}
                        <button class="ib restart" aria-label="Restart" title="Restart" disabled={busy.has(c.id)} onclick={() => act([c.id], () => App.RestartContainer(c.id))}>
                          <Icon name="restart" />
                        </button>
                        <button class="ib stop" aria-label="Stop" title="Stop" disabled={busy.has(c.id)} onclick={() => act([c.id], () => App.StopContainer(c.id))}>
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
              {#if hidden.length > 0}
                <tr class="hidden-stopped">
                  <td colspan="7">
                    {hidden.length} stopped ·
                    <button
                      type="button"
                      aria-label="Show {hidden.length} stopped {hidden.length === 1 ? 'container' : 'containers'} of {name}"
                      onclick={() => showStopped(group, hidden[0].id)}>Show</button
                    >
                  </td>
                </tr>
              {/if}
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

  .usage {
    margin-left: auto;
    color: var(--text-secondary);
  }

  .small {
    font-size: 12px;
  }

  .scroll-x {
    overflow-x: auto;
  }

  .t {
    min-width: 860px;
  }

  /* The fixed widths include the padding. */
  .t thead th {
    box-sizing: border-box;
  }

  /* Texts that can be cut: a smaller gap on the right leaves the image name
     readable at the minimum window width. */
  .t tr > :nth-child(-n + 4) {
    padding-right: 4px;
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

  .num {
    white-space: nowrap;
  }

  .row.off th,
  .row.off td {
    color: var(--text-muted);
  }

  .t .hidden-stopped td {
    padding: 6px 12px;
    color: var(--text-muted);
    font-size: 12px;
  }

  .hidden-stopped button {
    padding: 4px 6px;
    margin: 0 -2px;
    border: 0;
    border-radius: var(--radius-badge);
    background: none;
    color: var(--link);
    font: inherit;
    cursor: pointer;
  }

  .hidden-stopped button:hover {
    color: var(--link-hover);
    text-decoration: underline;
  }

  .hidden-stopped button:focus-visible {
    outline: 2px solid var(--accent);
  }

  .status {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  /* A narrow column cuts the uptime, never the mark. The margin turns the
     gap into a word space. */
  .mark {
    flex: none;
    margin-left: -3px;
  }
</style>
