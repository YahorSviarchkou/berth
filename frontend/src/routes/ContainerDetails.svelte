<script lang="ts">
  import { Events } from '@wailsio/runtime'
  import { StatsContainer, StreamError } from '../../bindings/events'
  import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { ContainerDetail } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
  import type { Sample } from '../../bindings/github.com/YahorSviarchkou/berth/internal/stats'
  import { removeContainer } from '../lib/actions'
  import Icon from '../lib/components/Icon.svelte'
  import PortLinks from '../lib/components/PortLinks.svelte'
  import Sparkline from '../lib/components/Sparkline.svelte'
  import Spinner from '../lib/components/Spinner.svelte'
  import StatusDot from '../lib/components/StatusDot.svelte'
  import {
    composeProject,
    detailStatus,
    healthOf,
    issueOf,
    isStopped,
    publishedPorts,
    stateTone,
    statusNote,
  } from '../lib/containers'
  import { docker, serial } from '../lib/docker.svelte'
  import { abbreviateHome, formatBytes, formatPercent, shortId } from '../lib/format'
  import { href, router, type Tab } from '../lib/router.svelte'
  import { attempt, errorText, layout } from '../lib/ui.svelte'
  import { coresText, cpuMaxText, cpuText, cpuTitle, memTitle } from '../lib/usage'
  import AccessTab from './details/AccessTab.svelte'
  import EnvTab from './details/EnvTab.svelte'
  import LogsTab from './details/LogsTab.svelte'
  import MountsTab from './details/MountsTab.svelte'

  let { id, tab }: { id: string; tab: Tab } = $props()

  // About three minutes at the stream's one sample per second.
  const historyLength = 180

  let detail = $state.raw<ContainerDetail | null>(null)
  let loadError = $state('')
  let busy = $state(false)
  let sample = $state.raw<Sample | null>(null)
  let cpuHistory = $state.raw<number[]>([])
  // The header's uptime counts to the last sample or load, with no timer.
  let now = $state(Date.now())
  // The stats stream stopped on an error: the cards keep its last values.
  let statsStale = $state(false)

  // One inspect at a time, so an older answer cannot overwrite a newer one.
  const load = serial(async () => {
    try {
      detail = await App.Container(id)
      now = Date.now()
      loadError = ''
    } catch (err) {
      loadError = errorText(err)
    }
  })

  const sameContainer = (other: string) => other === id || other.startsWith(id) || id.startsWith(other)

  $effect(() => {
    void load()
    void attempt(() => App.OpenContainer(id))
    const offStats = Events.On(StatsContainer, (ev) => {
      const s = ev.data
      if (!sameContainer(s.id)) return
      sample = s
      now = Date.now()
      statsStale = false
      cpuHistory = [...cpuHistory, s.cpuPercent].slice(-historyLength)
    })
    const offError = Events.On(StreamError, (ev) => {
      const e = ev.data
      if (e.kind === 'stats' && sameContainer(e.containerId)) statsStale = true
    })
    const offChange = docker.onChange((c) => {
      if (c.containers || c.resync) void load()
    })
    const offResume = docker.onResume(() => void attempt(() => App.OpenContainer(id)))
    return () => {
      offStats()
      offError()
      offChange()
      offResume()
      void App.CloseContainer(id).catch(() => {})
    }
  })

  // The details from Go carry no health; the container's entry in the list does.
  const health = $derived(healthOf(docker.containers.find((c) => sameContainer(c.id))?.status ?? ''))
  const issue = $derived(detail ? issueOf(detail.state, detail.exitCode, health) : null)

  const running = $derived(detail ? !isStopped(detail.state) : false)
  const project = $derived(composeProject(detail?.labels ?? null))
  const composeFiles = $derived(
    (detail?.labels?.['com.docker.compose.project.config_files'] ?? '').split(',').filter(Boolean),
  )
  const ports = $derived(publishedPorts(detail?.ports ?? null))
  const envCount = $derived(detail?.env?.length ?? 0)
  const mountCount = $derived((detail?.mounts?.length ?? 0) + (detail?.tmpfs?.length ?? 0))
  const stats = $derived(running ? sample : null)
  const stale = $derived(statsStale && stats !== null)

  const tabLabels = $derived<{ key: Tab; label: string }[]>([
    { key: 'logs', label: 'Logs' },
    { key: 'env', label: `Environment · ${envCount}` },
    { key: 'mounts', label: `Mounts · ${mountCount}` },
    { key: 'access', label: 'Shell & files' },
  ])

  // The container's own limit when it has one, otherwise the machine's cores.
  function coresLabel(s: Sample): string {
    const max = s.cpuMax / 100
    const cores = `${coresText(max)} ${max === 1 ? 'core' : 'cores'}`
    return max < s.onlineCpus ? `limit ${cores}` : cores
  }

  async function run(call: () => Promise<unknown>) {
    busy = true
    await attempt(call)
    busy = false
  }

  async function remove() {
    if (!detail) return
    if (await removeContainer(detail)) router.go(href.containers)
  }
</script>

{#snippet statusPill(d: ContainerDetail)}
  {@const tone = stateTone(d.state, issue)}
  <span class="pill {tone}" title={statusNote(d.state, d.exitCode, issue) || undefined}>
    <StatusDot {tone} size={7} />
    <span class:failed-text={issue === 'failed'}
      >{detailStatus(d.state, d.startedAt, d.finishedAt, d.exitCode, now)}{#if issue === 'unhealthy'}{' · unhealthy'}{:else if issue === 'failed'}<span
          class="sr-only">, failed</span
        >{/if}</span
    >
  </span>
{/snippet}

{#snippet nearNote(near: boolean)}{#if near}<span class="sr-only">, near its limit</span>{/if}{/snippet}

<div class="details">
  {#if !layout.logsFullScreen}
    <div class="top">
      <a class="crumb" href={href.containers}><Icon name="back" size={14} />Containers{project ? ` / ${project}` : ''}</a>

      {#if loadError && !detail}
        <div class="load-error">Could not load the container: {loadError}</div>
      {:else if !detail}
        <div class="muted"><Spinner /> Loading…</div>
      {:else}
        {#if loadError}
          <div class="load-error">Could not refresh the container: {loadError}</div>
        {/if}
        <div class="head">
          <div class="titles">
            <div class="title-line">
              <h1>{detail.name}</h1>
              {@render statusPill(detail)}
            </div>
            <div class="meta">
              <span>Image <span class="mono value">{detail.image}</span></span>
              <span>ID <span class="mono value">{shortId(detail.id)}</span></span>
              {#if ports.length > 0}<span>Ports <span class="mono value"><PortLinks {ports} /></span></span>{/if}
              {#if (detail.networks ?? []).length > 0}
                <span>Network <span class="mono value">{(detail.networks ?? []).join(', ')}</span></span>
              {/if}
              {#if composeFiles.length > 0}
                <span title={composeFiles.join('\n')}>
                  Compose <span class="mono value">{abbreviateHome(composeFiles[0])}</span>{#if composeFiles.length > 1}
                    <span> +{composeFiles.length - 1}</span>{/if}
                </span>
              {/if}
            </div>
          </div>
          <div class="buttons">
            <button
              class="btn"
              disabled={!running}
              title={running ? 'Open a shell in a terminal' : 'Start the container first'}
              onclick={() => attempt(() => App.OpenTerminal(id, 'sh'))}
            >
              <Icon name="term" size={14} />Open shell
            </button>
            {#if running}
              <button class="btn restart" disabled={busy} onclick={() => run(() => App.RestartContainer(id))}>
                <Icon name="restart" size={14} />Restart
              </button>
              <button class="btn stop" disabled={busy} onclick={() => run(() => App.StopContainer(id))}>
                <Icon name="stop" size={14} />Stop
              </button>
            {:else}
              <button class="btn start" disabled={busy} onclick={() => run(() => App.StartContainer(id))}>
                <Icon name="play" size={14} />Start
              </button>
            {/if}
            <button class="btn del" disabled={busy} onclick={remove}><Icon name="trash" size={14} />Remove</button>
          </div>
        </div>

        <div class="cards" class:stale title={stale ? 'Stats stopped updating' : undefined}>
          <div class="card" title={stats && !stale ? cpuTitle(stats) : undefined}>
            <div class="card-head"><span>CPU</span>{#if stats && stats.cpuMax > 0}<span>{coresLabel(stats)}</span>{/if}</div>
            <div class="mono big">
              {#if stats}<span class:near-limit={stats.cpuNear}>{cpuText(stats.cpuPercent, 0)}{@render nearNote(stats.cpuNear)}</span>
                <span class="pct">{cpuMaxText(stats.cpuMax)}</span>{:else}—{/if}
            </div>
            <Sparkline values={running ? cpuHistory : []} />
          </div>
          <div class="card" title={stats && !stale ? memTitle(stats) : undefined}>
            <div class="card-head"><span>Memory</span>{#if stats && stats.memLimit > 0}<span>limit {formatBytes(stats.memLimit)}</span>{/if}</div>
            <div class="mono big">
              {#if stats}<span class:near-limit={stats.memNear}>{formatBytes(stats.memUsage)}{@render nearNote(stats.memNear)}</span>
                <span class="pct">{formatPercent(stats.memPercent, 0)}</span>{:else}—{/if}
            </div>
            <div class="bar" class:near={stats?.memNear}><div style:width="{Math.min(100, stats?.memPercent ?? 0)}%"></div></div>
          </div>
          <div class="card">
            <div class="card-head">Network I/O</div>
            <div class="mono io">
              {#if stats}↓ {formatBytes(stats.netRx)}<br />↑ {formatBytes(stats.netTx)}{:else}—{/if}
            </div>
          </div>
          <div class="card">
            <div class="card-head">Block I/O</div>
            <div class="mono io">
              {#if stats}read {formatBytes(stats.blockRead)}<br />write {formatBytes(stats.blockWrite)}{:else}—{/if}
            </div>
          </div>
        </div>
      {/if}
    </div>
  {/if}

  {#if detail}
    {@const d = detail}
    {#if !layout.logsFullScreen}
      <nav class="tabs" aria-label="Container sections">
        {#each tabLabels as t (t.key)}
          <a aria-current={tab === t.key ? 'page' : undefined} class:active={tab === t.key} href={href.container(id, t.key)}>{t.label}</a>
        {/each}
      </nav>
    {/if}

    {#snippet heading()}
      <span class="compact-name">{d.name}</span>
      {@render statusPill(d)}
    {/snippet}

    <div class="panel" class:full={layout.logsFullScreen}>
      {#if tab === 'logs'}
        <LogsTab {id} running={detail.state === 'running'} startedAt={detail.startedAt} {heading} />
      {:else if tab === 'env'}
        <EnvTab env={detail.env ?? []} />
      {:else if tab === 'mounts'}
        <MountsTab mounts={detail.mounts ?? []} tmpfs={detail.tmpfs ?? []} />
      {:else}
        <AccessTab
          {id}
          name={detail.name}
          rootFs={detail.rootFs}
          rootFsNote={detail.rootFsNote}
          workingDir={detail.workingDir}
          {running}
        />
      {/if}
    </div>
  {/if}
</div>

<style>
  .details {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-height: 0;
  }

  .top {
    padding: 16px 20px 0;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .crumb {
    font-size: 12px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    align-self: flex-start;
  }

  .crumb:hover {
    color: var(--text);
    text-decoration: none;
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 16px;
  }

  .titles {
    display: flex;
    flex-direction: column;
    gap: 6px;
    flex: 1 1 400px;
    min-width: 0;
  }

  .title-line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
  }

  h1 {
    margin: 0;
    font-size: 20px;
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    padding: 3px 8px;
    border-radius: 999px;
    background: var(--bg-hover);
    color: var(--text-secondary);
  }

  .pill.running {
    background: var(--badge-running-bg);
    color: var(--badge-running);
  }

  .pill.busy {
    background: var(--badge-amber-bg);
    color: var(--badge-amber);
  }

  .pill.failed {
    background: var(--bg-danger);
  }

  .meta {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 16px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .value {
    color: var(--text-code);
    overflow-wrap: anywhere;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  .cards {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
  }

  /* Four cards stay on one row down to the 960 px minimum window width. */
  .cards .card {
    flex-basis: 160px;
    min-width: 0;
  }

  .cards.stale {
    opacity: 0.45;
  }

  .card-head {
    display: flex;
    justify-content: space-between;
    font-size: 12px;
    color: var(--text-muted);
  }

  .big {
    font-size: 22px;
    font-weight: 500;
  }

  .pct {
    font-size: 13px;
    color: var(--text-muted);
  }

  .bar {
    height: 6px;
    border-radius: 3px;
    background: var(--bg-hover);
    margin-top: 15px;
  }

  .bar div {
    height: 6px;
    border-radius: 3px;
    background: var(--accent);
  }

  .bar.near div {
    background: var(--near-limit);
  }

  .io {
    font-size: 15px;
    line-height: 1.5;
  }

  .tabs {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    padding: 0 20px;
    margin-top: 16px;
    border-bottom: 1px solid var(--border);
  }

  .tabs a {
    padding: 12px;
    border-bottom: 2px solid transparent;
    color: var(--text-muted);
    font: 500 13px var(--font-sans);
  }

  .tabs a:hover {
    color: var(--text);
    text-decoration: none;
  }

  .tabs a.active {
    color: var(--text-strong);
    border-bottom-color: var(--accent);
  }

  /* The page fills the window; the log pane takes the height left, so the
     page itself does not scroll on the Logs tab. */
  .panel {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-height: 0;
    padding: 16px 20px 20px;
  }

  .panel.full {
    padding: 12px;
  }

  .compact-name {
    font-size: 14px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 280px;
  }
</style>
