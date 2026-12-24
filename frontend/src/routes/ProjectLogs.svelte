<!--
  The logs of a compose project as one: the containers of all its services
  merged by time, the newest line at the bottom, with a list of the services
  that switches them on and off. The filter only hides lines: the streams go
  on, so a service comes back with what it wrote meanwhile.
-->
<script lang="ts">
  import { Events } from '@wailsio/runtime'
  import { onDestroy, onMount, untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { LogsProject, StreamError } from '../../bindings/events'
  import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { ProjectLogBatch } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { ProjectLine, Source } from '../../bindings/github.com/YahorSviarchkou/berth/internal/logs'
  import Icon from '../lib/components/Icon.svelte'
  import LogView from '../lib/components/LogView.svelte'
  import SearchBox from '../lib/components/SearchBox.svelte'
  import StatusDot from '../lib/components/StatusDot.svelte'
  import { isRunning, isStopped, listIssue, listStatus, stateTone } from '../lib/containers'
  import { docker } from '../lib/docker.svelte'
  import { LogStream, SharedLogBuffer, type LogLine } from '../lib/logs.svelte'
  import { groupSources, ServiceColors, sourceKey, type LogService, type LogSource } from '../lib/projectlogs'
  import { projects } from '../lib/projects.svelte'
  import { href, type ProjectLogsFrom } from '../lib/router.svelte'
  import { layout, toasts } from '../lib/ui.svelte'

  let { project, from }: { project: string; from: ProjectLogsFrom } = $props()

  const maxLines = 50_000
  const maxMB = 32
  // The columns of the longest name shown whole.
  const maxLabel = 20
  // Rows of the services list from which on it can be searched.
  const searchFrom = 10
  const limitText = `${maxLines.toLocaleString('en-US')} lines or ${maxMB} MB`

  const tails = [100, 500, 1000, 5000].map((n) => ({ value: n, label: String(n) }))

  type Row = ProjectLine & LogLine

  const buffer = new SharedLogBuffer<Row>(maxLines, maxMB * 1024 * 1024)
  const colors = new ServiceColors()

  let follow = $state(true)
  let tail = $state(500)
  let stoppedError = $state('')
  let ready = $state(false)
  // The containers of this stream, the removed ones too while they have lines.
  let containers = $state.raw<Source[]>([])

  const services = $derived(groupSources(project, containers))
  const sources = $derived(services.flatMap((s) => s.sources))
  const byIndex = $derived(new Map(sources.flatMap((s) => s.containers.map((c) => [c.index, s] as const))))

  // The filter, by LogSource.key, so it outlives a restart of the stream and
  // of the containers.
  const hidden = new SvelteSet<string>()
  // Every key seen so far, with its service.
  const known = new Map<string, string>()
  // "Only" was the last choice: services that appear later stay hidden.
  let exclusive = $state(false)

  const visible = $derived(sources.filter((s) => !hidden.has(s.key)))
  const only = $derived.by(() => {
    const off = new Set(sources.filter((s) => hidden.has(s.key)).flatMap((s) => s.containers.map((c) => c.index)))
    if (off.size === 0) return null
    return { key: [...off].join(), test: (l: Row) => !off.has(l.src) }
  })

  const stream = new LogStream<ProjectLogBatch & { error?: string }>(
    () => App.FollowProjectLogs(project, tail),
    (b) => {
      if (b.error !== undefined) {
        stream.over()
        follow = false
        stoppedError = b.error
      } else take(b)
    },
    (err) => toasts.error(err),
  )

  function take(b: ProjectLogBatch) {
    if (b.sources) update(b.sources)
    const lines: Row[] = b.lines ?? []
    if (b.skipped > 0 && lines.length > 0) {
      buffer.append([
        {
          ...lines[0],
          seq: lines[0].seq - 0.5,
          src: -1,
          level: '',
          mark: true,
          text: `… ${b.skipped.toLocaleString('en-US')} lines left out here: the project writes faster than this view shows. Export has them.`,
        },
      ])
    }
    buffer.append(lines)
    ready = b.ready
  }

  function update(current: Source[]) {
    // Go forgets a removed container; here it stays while it has lines.
    const next = new Map(containers.filter((c) => buffer.holds(c.index)).map((c) => [c.index, { ...c, gone: true }]))
    for (const c of current) next.set(c.index, c)
    containers = [...next.values()].sort((a, b) => a.index - b.index)
    colors.assign(containers.map((c) => c.service || c.name))
    for (const c of containers) {
      const key = sourceKey(c)
      const service = c.service || c.name
      if (known.has(key)) continue
      // A new replica goes the way of its service.
      const siblings = [...known].filter(([, s]) => s === service).map(([k]) => k)
      if (siblings.length > 0 ? siblings.every((k) => hidden.has(k)) : exclusive) hidden.add(key)
      known.set(key, service)
    }
  }

  // Go sends the last lines again, so the view starts over.
  function startStream() {
    buffer.clear()
    containers = []
    ready = false
    stoppedError = ''
    stream.start()
  }

  onMount(() => {
    startStream()
    const offLines = Events.On(LogsProject, (ev) => stream.receive(ev.data))
    const offError = Events.On(StreamError, (ev) => {
      const { kind, gen, error } = ev.data
      if (kind === 'logs') stream.receive({ project, gen, error, sources: null, lines: null, skipped: 0, ready: true })
    })
    const offResume = docker.onResume(() => {
      if (follow) startStream()
    })
    return () => {
      offLines()
      offError()
      offResume()
    }
  })

  onDestroy(() => stream.stop())

  function setFollow(on: boolean) {
    follow = on
    if (on) startStream()
    else stream.stop()
  }

  function setTail(value: number) {
    tail = value
    if (follow) startStream()
  }

  function show(keys: string[], on: boolean) {
    for (const k of keys) {
      if (on) hidden.delete(k)
      else hidden.add(k)
    }
    if (hidden.size === 0) exclusive = false
  }

  function showAll() {
    hidden.clear()
    exclusive = false
  }

  function showOnly(keys: string[]) {
    hidden.clear()
    for (const k of known.keys()) if (!keys.includes(k)) hidden.add(k)
    exclusive = true
  }

  // Whether exactly these are shown, so that Only turns into All.
  function isOnly(keys: string[]): boolean {
    return hidden.size > 0 && visible.length === keys.length && visible.every((s) => keys.includes(s.key))
  }

  const labelWidth = $derived(Math.min(maxLabel, Math.max(0, ...sources.map((s) => s.label.length))))

  // Kept per container, not made for every row.
  const labels = $derived(
    new Map(
      [...byIndex].map(([index, s]) => [
        index,
        {
          text: s.label,
          color: colors.of(s.service),
          title: s.containers.find((c) => c.index === index)?.name ?? s.label,
        },
      ]),
    ),
  )

  const states = $derived(new Map(docker.containers.map((c) => [c.id, c])))

  function stateOf(s: LogSource) {
    const last = s.containers[s.containers.length - 1]
    const c = last.gone ? undefined : states.get(last.id)
    if (last.error) return { tone: 'stopped' as const, word: 'no log', title: `Its log cannot be read: ${last.error}` }
    if (last.waiting) return { tone: 'stopped' as const, word: 'waiting', title: 'Berth follows 50 containers at once; this one waits until another stops' }
    if (!c) return { tone: 'stopped' as const, word: 'removed', title: last.name }
    const word = isRunning(c.state) ? '' : isStopped(c.state) ? (c.state === 'created' ? 'created' : 'stopped') : c.state
    return { tone: stateTone(c.state, listIssue(c)), word, title: `${last.name} · ${listStatus(c.state, c.status, docker.sinceLoad)}` }
  }

  let find = $state('')
  const listed = $derived.by((): LogService[] => {
    const q = find.trim().toLowerCase()
    if (!q || sources.length < searchFrom) return services
    return services.flatMap((s) => {
      if (s.name.toLowerCase().includes(q)) return [s]
      const match = s.sources.filter((x) => x.label.toLowerCase().includes(q))
      return match.length > 0 ? [{ ...s, sources: match }] : []
    })
  })

  const own = $derived(projects.containersOf(project))
  const summary = $derived(
    own.length === 0 ? 'no containers' : `${own.filter((c) => isRunning(c.state)).length} of ${own.length} running`,
  )

  // Read with every batch: the limit can start to bite at any of them.
  const head = $derived.by(() => {
    void buffer.version
    const names = new Set<string>()
    for (const [index, s] of byIndex) {
      if (buffer.cut.has(index) || s.containers.some((c) => c.index === index && c.cut)) names.add(s.label)
    }
    if (names.size === 0) return ''
    const list = [...names]
    const text = list.length > 5 ? `${list.slice(0, 5).join(', ')} and ${list.length - 5} more` : list.join(', ')
    return `Older lines of ${text} were dropped: this view keeps ${limitText} in all.`
  })

  const placeholder = $derived.by(() => {
    if (!ready) return follow ? 'Reading the last lines…' : ''
    if (sources.length === 0) return 'The project has no containers. Their logs show here once they are created.'
    if (visible.length === 0) return 'No service is chosen.'
    return ''
  })

  // Containers whose log Docker still has and can read.
  const exportable = $derived(
    visible.flatMap((s) => s.containers.filter((c) => !c.gone && !c.error)).map((c) => c.id),
  )

  // Back to the group, not to the top of the list.
  function back() {
    if (from === 'projects') projects.reveal = project
    else projects.scrollTo = project
  }
</script>

{#snippet title()}
  <span class="name">{project}</span>
{/snippet}

{#snippet onlyButton(keys: string[], name: string)}
  {@const on = isOnly(keys)}
  <button
    class="only"
    class:on
    aria-label={on ? 'Show all services' : `Show only ${name}`}
    title={on ? 'Show all services' : `Show only ${name}`}
    onclick={() => (on ? showAll() : showOnly(keys))}>{on ? 'All' : 'Only'}</button
  >
{/snippet}

{#snippet side()}
  {#if sources.length > 1 || hidden.size > 0}
    <div class="services" role="group" aria-label="Services shown">
      <div class="services-head">
        <span>{hidden.size === 0 ? `Services · ${services.length}` : `${visible.length} of ${sources.length} shown`}</span>
        <button class="only on" disabled={hidden.size === 0} onclick={showAll}>All</button>
      </div>
      {#if sources.length >= searchFrom}
        <SearchBox bind:value={find} placeholder="Find service" label="Find service" compact />
      {/if}
      <div class="services-list">
        {#each listed as svc (svc.name)}
          {@const many = svc.sources.length > 1}
          {#if many}
            {@const keys = svc.sources.map((s) => s.key)}
            {@const off = keys.filter((k) => hidden.has(k)).length}
            <div class="service">
              <label class:off={off === keys.length}>
                <input
                  type="checkbox"
                  checked={off < keys.length}
                  indeterminate={off > 0 && off < keys.length}
                  onchange={() => show(keys, off > 0)}
                />
                <span class="mono what" style:color={off < keys.length ? colors.of(svc.name) : undefined} title={svc.name}>{svc.name}</span>
                <span class="word">×{keys.length}</span>
              </label>
              {@render onlyButton(keys, svc.name)}
            </div>
          {/if}
          {#each svc.sources as s (s.key)}
            {@const off = hidden.has(s.key)}
            {@const st = stateOf(s)}
            <div class="service" class:child={many}>
              <label class:off title={st.title}>
                <input type="checkbox" checked={!off} onchange={(e) => show([s.key], e.currentTarget.checked)} />
                <StatusDot tone={st.tone} size={7} />
                <span class="mono what" style:color={off ? undefined : colors.of(svc.name)}>{s.label}</span>
                {#if st.word}<span class="word">{st.word}</span>{/if}
              </label>
              {@render onlyButton([s.key], s.label)}
            </div>
          {/each}
        {:else}
          <div class="none">No service matches.</div>
        {/each}
      </div>
    </div>
  {/if}
{/snippet}

<div class="screen" class:full={layout.logsFullScreen}>
  {#if !layout.logsFullScreen}
    <div class="top">
      <a class="crumb" href={from === 'projects' ? href.projects : href.containers} onclick={back}>
        <Icon name="back" size={14} />{from === 'projects' ? 'Projects' : 'Containers'}
      </a>
      <h1>{project}</h1>
      <span class="muted">Logs of all services, merged by time · {summary}</span>
    </div>
  {/if}
  <LogView
    {buffer}
    {follow}
    onfollow={setFollow}
    {tail}
    {tails}
    ontail={setTail}
    unit="lines each"
    unitTitle="How many lines to read back of every container"
    {only}
    label={(l) => labels.get(l.src) ?? null}
    {labelWidth}
    keepPlace
    {head}
    notice={stoppedError ? `Log stream stopped: ${stoppedError}` : ''}
    {placeholder}
    onexport={() => App.ExportProjectLogs(project, exportable)}
    exportDisabled={exportable.length > 0 ? '' : 'No service with a log is chosen'}
    hint="Export saves the whole logs of the services shown, merged, as a .log file to your Downloads folder. This view keeps {limitText}."
    heading={title}
    {side}
  />
</div>

<style>
  .screen {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-height: 0;
    padding: 16px 20px 20px;
  }

  .screen.full {
    padding: 12px;
  }

  .top {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 6px 12px;
    font-size: 12px;
  }

  .crumb {
    flex-basis: 100%;
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--text-muted);
  }

  .crumb:hover {
    color: var(--text);
    text-decoration: none;
  }

  h1 {
    margin: 0;
    font-size: 20px;
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .name {
    font-size: 14px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 280px;
  }

  .services {
    flex: none;
    width: 210px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-height: 0;
    font-size: 12px;
  }

  .services > :global(.search) {
    flex: none;
    min-width: 0;
  }

  .services-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 8px;
    color: var(--text-muted);
  }

  .services-list {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: 4px 0;
    border: 1px solid var(--border);
    border-radius: var(--radius-card);
    background: var(--bg-code);
  }

  .service {
    display: flex;
    align-items: center;
    padding-right: 7px;
  }

  .service:hover,
  .service:focus-within {
    background: var(--bg-row-hover);
  }

  .service label {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    height: 26px;
    padding-left: 8px;
    cursor: pointer;
  }

  .service.child label {
    padding-left: 24px;
  }

  .service input {
    flex: none;
    margin: 0;
    accent-color: var(--accent);
  }

  .what {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .word {
    flex: none;
    color: var(--text-muted);
    font-size: 11px;
  }

  .off .what {
    color: var(--text-muted);
  }

  .only {
    flex: none;
    height: 20px;
    padding: 0 6px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-badge);
    background: var(--bg-button);
    color: var(--text-button);
    font: 11px var(--font-sans);
    cursor: pointer;
  }

  .only:hover:not(:disabled) {
    background: var(--bg-button-hover);
    color: var(--text-strong);
  }

  .only:focus-visible {
    outline: 2px solid var(--accent);
  }

  .only:disabled {
    opacity: 0.45;
    cursor: default;
  }

  /* Shown for the row under the pointer or the focus, and for the one that
     is alone; invisible ones still take the focus. */
  .service .only:not(.on) {
    opacity: 0;
  }

  .service:hover .only,
  .service .only:focus-visible {
    opacity: 1;
  }

  .none {
    padding: 6px 10px;
    color: var(--text-muted);
  }
</style>
