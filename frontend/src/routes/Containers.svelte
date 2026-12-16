<script lang="ts">
  import { SvelteSet } from 'svelte/reactivity'
  import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { Group } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import type { Container } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
  import { removeContainer, removeStopped } from '../lib/actions'
  import FilterChips from '../lib/components/FilterChips.svelte'
  import Icon from '../lib/components/Icon.svelte'
  import PortLinks from '../lib/components/PortLinks.svelte'
  import SearchBox from '../lib/components/SearchBox.svelte'
  import StatusDot from '../lib/components/StatusDot.svelte'
  import VirtualRows from '../lib/components/VirtualRows.svelte'
  import { isRunning, isStopped, listStatus, publishedPorts, stateTone } from '../lib/containers'
  import { docker } from '../lib/docker.svelte'
  import { abbreviateHome, formatBytes, formatPercent, relativeTo } from '../lib/format'
  import { href, router } from '../lib/router.svelte'
  import { attempt, copyText } from '../lib/ui.svelte'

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


  function groupKey(g: Group): string {
    return g.standalone ? '\u0000standalone' : g.project.name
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

  function openRow(e: MouseEvent, c: Container) {
    if ((e.target as HTMLElement).closest('button, a')) return
    router.go(href.container(c.id))
  }
</script>

<div class="toolbar">
  <SearchBox bind:value={query} placeholder="Search by name, image or port" label="Search containers" />
  <FilterChips options={chips} bind:value={filter} label="Filter by state" />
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
    {@const files = group.project.configFiles ?? []}
    {@const running = runningIn(group)}
    {@const startable = (group.containers ?? []).filter((c) => isStopped(c.state))}
    <!-- The group actions take the whole project; say how many when a search or filter hides some of it. -->
    {@const partial = rows.length < (group.containers ?? []).length}
    <section>
      <div class="group-head">
        {#if group.standalone}
          <div class="title-line">
            <span class="group-name">Standalone</span>
            <span class="muted small">{rows.length} {rows.length === 1 ? 'container' : 'containers'}</span>
          </div>
        {:else}
          <div class="titles">
            <div class="title-line">
              <span class="group-name">{group.project.name}</span>
              <span class="muted small">compose · {running.length} of {(group.containers ?? []).length} running</span>
            </div>
            {#if files.length > 0 || group.project.workingDir}
              <div class="files">
                <Icon name="file" size={13} />
                {#if files.length > 0}
                  {#each files as f, i (f)}
                    {#if i > 0}<span>+</span>{/if}
                    <span class="mono path" title={f}>
                      {i === 0 ? abbreviateHome(f) : abbreviateHome(relativeTo(group.project.workingDir, f))}
                    </span>
                  {/each}
                  <button class="sib" aria-label="Copy compose file path" title="Copy compose file path" onclick={() => copyText(files.join(' '))}>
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
          <div class="grow"></div>
          {#if running.length > 0}
            <button
              class="btn"
              disabled={busyIn(group)}
              onclick={() => act(running.map((c) => c.id), () => App.RestartContainers(running.map((c) => c.id)))}
            >
              <Icon name="restart" size={14} />Restart all{partial ? ` ${running.length}` : ''}
            </button>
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
        {/if}
      </div>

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
    </section>
  {/each}
</main>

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

  .titles {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }

  .title-line {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 10px;
  }

  .group-name {
    font-weight: 600;
    font-size: 14px;
  }

  .small {
    font-size: 12px;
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

  .grow {
    flex: 1;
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
