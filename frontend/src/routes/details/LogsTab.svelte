<script lang="ts">
  import { Events } from '@wailsio/runtime'
  import { onDestroy, onMount, untrack, type Snippet } from 'svelte'
  import { LogsLines, StreamEnded, StreamError } from '../../../bindings/events'
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type { LogBatch, StreamError as StreamErrorData } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type { Line } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/logs'
  import Icon from '../../lib/components/Icon.svelte'
  import SearchBox from '../../lib/components/SearchBox.svelte'
  import { docker } from '../../lib/docker.svelte'
  import { formatLogTime } from '../../lib/format'
  import { copyText, layout, toasts } from '../../lib/ui.svelte'

  // running and startedAt come from the details screen, which reloads them
  // on every container change. heading names the container in full screen,
  // where the details screen around the logs is hidden.
  let {
    id,
    running,
    startedAt,
    heading,
  }: { id: string; running: boolean; startedAt: string; heading?: Snippet } = $props()

  // "All" is logs.MaxTail in Go, which documents the cap.
  const allCap = 100_000
  const tails = [100, 500, 1000, 5000, allCap] as const
  const rowHeight = 20
  const overscan = 20

  let follow = $state(true)
  let timestamps = $state(false)
  let tail: number = $state(500)
  let filter = $state('')
  let exporting = $state(false)
  // Why the stream stopped on its own, shown after the last line.
  let stoppedError = $state('')
  // The log ended because the container stopped; Follow stays on and the
  // stream starts again once the container runs.
  let ended = $state(false)
  // startedAt of the run the stream followed: a new start time means the
  // container ran again, even when its stop and start reached the details
  // screen as one change.
  let followedStart = ''
  let savedPath = $state('')

  // The buffer is mutated in place; `version` tells Svelte it changed.
  const lines: Line[] = []
  let maxLen = 0
  let version = $state(0)
  let streaming = false
  // Generation of the stream FollowLogs started, 0 until the call returns.
  // Batches of a replaced stream can still arrive and carry another one.
  let gen = 0
  // Events that arrive before FollowLogs has returned the generation.
  type Early = { kind: 'lines'; batch: LogBatch } | { kind: 'ended'; gen: number } | { kind: 'error'; e: StreamErrorData }
  let early: Early[] = []
  let calls = 0

  let pane: HTMLDivElement | undefined = $state()
  let scrollTop = $state(0)
  let viewport = $state(0)
  let stick = true

  const fullScreen = $derived(layout.logsFullScreen)

  const notice = $derived(
    stoppedError ? `Log stream stopped: ${stoppedError}` : ended ? 'Container stopped. Waiting for it to start…' : '',
  )

  function clear() {
    lines.length = 0
    maxLen = 0
    stick = true
    version++
  }

  function trim() {
    if (lines.length > tail) lines.splice(0, lines.length - tail)
  }

  // FollowLogs replaces the previous stream on the Go side and sends the last
  // `tail` lines again, so the buffer starts over.
  function startStream() {
    clear()
    stoppedError = ''
    ended = false
    followedStart = startedAt
    streaming = true
    gen = 0
    early = []
    const call = ++calls
    App.FollowLogs(id, tail).then(
      (g) => {
        if (call !== calls || !streaming) {
          // Stopped or replaced before Go answered. Go keeps a newer stream,
          // so stopping this generation is safe either way.
          if (g) void App.StopLogs(g).catch(() => {})
          return
        }
        gen = g
        const held = early
        early = []
        for (const e of held) handle(e)
      },
      (err) => {
        if (call === calls) toasts.error(err)
      },
    )
  }

  function stopStream() {
    if (!streaming) return
    streaming = false
    early = []
    // With gen still 0 the FollowLogs callback stops the stream once it knows it.
    if (gen) void App.StopLogs(gen).catch(() => {})
  }

  // Applies an event of the current stream; events of other generations
  // belong to streams this tab replaced.
  function handle(e: Early) {
    if (!streaming) return
    if (gen === 0) {
      early.push(e)
      return
    }
    switch (e.kind) {
      case 'lines':
        if (e.batch.gen === gen) append(e.batch)
        break
      case 'ended':
        if (e.gen !== gen) break
        // The Go stream is over; there is nothing to stop.
        streaming = false
        ended = true
        break
      case 'error':
        if (e.e.gen !== gen) break
        streaming = false
        follow = false
        stoppedError = e.e.error
        break
    }
  }

  function append(batch: LogBatch) {
    for (const l of batch.lines ?? []) {
      lines.push(l)
      if (l.text.length > maxLen) maxLen = l.text.length
    }
    trim()
    version++
  }

  onMount(() => {
    if (follow) startStream()
    const offLines = Events.On(LogsLines, (ev) => handle({ kind: 'lines', batch: ev.data }))
    const offEnded = Events.On(StreamEnded, (ev) => {
      if (ev.data.kind === 'logs') handle({ kind: 'ended', gen: ev.data.gen })
    })
    const offError = Events.On(StreamError, (ev) => {
      if (ev.data.kind === 'logs') handle({ kind: 'error', e: ev.data })
    })
    const offResume = docker.onResume(() => {
      if (follow) startStream()
    })
    return () => {
      offLines()
      offEnded()
      offError()
      offResume()
    }
  })

  // Follow the container again once it runs after the log ended. A clean
  // re-read of the tail avoids duplicate lines.
  $effect(() => {
    if (ended && follow && running && startedAt !== followedStart) untrack(startStream)
  })

  onDestroy(() => {
    stopStream()
    layout.logsFullScreen = false
  })

  // Toggling only changes the layout around the pane: the stream goes on.
  function toggleFullScreen() {
    layout.logsFullScreen = !layout.logsFullScreen
  }

  function onKey(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !fullScreen || e.defaultPrevented) return
    // In the filter, Esc clears the text first, as it does outside full screen.
    if (e.target instanceof HTMLInputElement && e.target.type === 'search' && filter) {
      e.preventDefault()
      filter = ''
      return
    }
    e.preventDefault()
    layout.logsFullScreen = false
  }

  function setFollow(on: boolean) {
    follow = on
    ended = false
    if (on) startStream()
    else stopStream()
  }

  function setTail(value: number) {
    tail = value
    if (follow) startStream()
    else {
      trim()
      version++
    }
  }

  const view = $derived.by(() => {
    void version
    const q = filter.trim().toLowerCase()
    return { list: q ? lines.filter((l) => l.text.toLowerCase().includes(q)) : lines }
  })

  const range = $derived.by(() => {
    const n = view.list.length
    const start = Math.max(0, Math.floor(scrollTop / rowHeight) - overscan)
    const end = Math.min(n, Math.ceil((scrollTop + viewport) / rowHeight) + overscan)
    return { start, end: Math.max(start, end) }
  })

  const shown = $derived(view.list.slice(range.start, range.end))

  // Monospace text, so the widest line sets the scroll width without measuring.
  const width = $derived.by(() => {
    void version
    return `calc(${maxLen + (timestamps ? 25 : 0)}ch + 28px)`
  })

  function onScroll() {
    if (!pane) return
    scrollTop = pane.scrollTop
    stick = pane.scrollTop + pane.clientHeight >= pane.scrollHeight - rowHeight * 2
  }

  $effect(() => {
    if (!pane) return
    const el = pane
    // Full screen and window resizes change the pane's height: recompute the
    // rows in view, and keep the newest line in view while following.
    const ro = new ResizeObserver(() => {
      viewport = el.clientHeight
      if (follow && stick) el.scrollTop = el.scrollHeight
      scrollTop = el.scrollTop
    })
    ro.observe(el)
    viewport = el.clientHeight
    return () => ro.disconnect()
  })

  // Keep the newest line in view while following, unless the user scrolled up.
  $effect(() => {
    void view
    void notice
    if (!pane || !follow || !stick) return
    pane.scrollTop = pane.scrollHeight
    scrollTop = pane.scrollTop
  })

  function levelClass(level: string): string {
    const l = level.toUpperCase()
    if (l === 'WARN' || l === 'WARNING') return 'warn'
    if (l === 'ERROR' || l === 'ERR' || l === 'FATAL' || l === 'CRITICAL' || l === 'PANIC') return 'error'
    return ''
  }

  function lineText(l: Line): string {
    return timestamps ? `${formatLogTime(l.time)}  ${l.text}` : l.text
  }

  function copyVisible() {
    const list = view.list
    if (list.length === 0) return
    void copyText(list.map(lineText).join('\n'), `Copied ${list.length} ${list.length === 1 ? 'line' : 'lines'}`)
  }

  async function exportLog() {
    exporting = true
    try {
      savedPath = await App.ExportLogs(id)
      toasts.show('Log exported')
    } catch (err) {
      toasts.error(err)
    } finally {
      exporting = false
    }
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="logs">
  <div class="bar">
    {#if fullScreen && heading}
      <div class="heading">{@render heading()}</div>
    {/if}
    <SearchBox bind:value={filter} placeholder="Filter text" label="Filter logs" compact />
    <label class="check">
      <input type="checkbox" checked={follow} onchange={(e) => setFollow(e.currentTarget.checked)} />Follow
    </label>
    <label class="check"><input type="checkbox" bind:checked={timestamps} />Timestamps</label>
    <div class="grow"></div>
    <label class="last">
      Last
      <select aria-label="Number of lines" value={tail} onchange={(e) => setTail(Number(e.currentTarget.value))}>
        {#each tails as t (t)}
          <option value={t}>{t === allCap ? 'All' : t}</option>
        {/each}
      </select>
      lines
    </label>
    <button class="btn" disabled={view.list.length === 0} onclick={copyVisible}><Icon name="copy" size={14} />Copy</button>
    <button class="btn" disabled={exporting} onclick={exportLog}><Icon name="download" size={14} />Export .log</button>
    <button
      class="btn"
      aria-label={fullScreen ? 'Exit full screen' : 'Expand logs to full screen'}
      title={fullScreen ? 'Exit full screen (Esc)' : 'Expand logs to full screen'}
      onclick={toggleFullScreen}
    >
      <Icon name={fullScreen ? 'collapse' : 'expand'} size={14} />{fullScreen ? 'Exit full screen' : 'Expand'}
    </button>
  </div>

  <div class="pane mono" bind:this={pane} onscroll={onScroll}>
    {#if view.list.length === 0}
      <div class="placeholder">
        {#if lines.length > 0}No lines match the filter.{:else if notice}{notice}{:else if follow}Waiting for log lines…{:else}Follow
          is off.{/if}
      </div>
    {:else}
      {@const extra = notice ? 1 : 0}
      <div class="sizer" style:height="{(view.list.length + extra) * rowHeight + 24}px" style:min-width={width}>
        <div class="rows" style:transform="translateY({range.start * rowHeight}px)">
          {#each shown as l}
            <div class="line {levelClass(l.level)}">{#if timestamps}<span class="ts">{formatLogTime(l.time)}</span>{/if}{l.text}</div>
          {/each}
        </div>
        {#if notice}
          <div class="line stopped" style:top="{12 + view.list.length * rowHeight}px">{notice}</div>
        {/if}
      </div>
    {/if}
  </div>

  <div class="hint" class:hidden={fullScreen}>
    {#if savedPath}
      Saved to <span class="mono">{savedPath}</span>
      <button class="sib" aria-label="Copy path" title="Copy path" onclick={() => copyText(savedPath)}><Icon name="copy" size={13} /></button>
    {:else}
      Export saves the whole log as a .log file to your Downloads folder. Memory keeps the last {tail.toLocaleString('en-US')} lines.
    {/if}
  </div>
</div>

<style>
  .logs {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-height: 0;
  }

  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
  }

  .grow {
    flex: 1;
  }

  .heading {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }

  .hint.hidden {
    display: none;
  }

  .check {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .check input {
    accent-color: var(--accent);
  }

  .last {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
    color: var(--text-muted);
  }

  select {
    height: 32px;
    padding: 0 8px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-button);
    color: var(--text);
    font: 12px var(--font-sans);
  }

  .pane {
    flex: 1 1 0;
    min-height: 100px;
    border: 1px solid var(--border);
    border-radius: var(--radius-card);
    background: var(--bg-code);
    overflow: auto;
    font-size: 12px;
    color: var(--text-code);
  }

  .sizer {
    position: relative;
    padding: 0 14px;
  }

  .rows {
    position: absolute;
    top: 12px;
    left: 14px;
    right: 14px;
  }

  .line {
    height: 20px;
    line-height: 20px;
    white-space: pre;
    tab-size: 4;
  }

  .line.warn {
    color: var(--warn-text);
  }

  .line.error {
    color: var(--error-text);
  }

  .ts {
    display: inline-block;
    margin-right: 2ch;
    color: var(--text-muted);
  }

  .stopped {
    position: absolute;
    left: 14px;
    color: var(--text-muted);
    font-family: var(--font-sans);
  }

  .line.warn .ts,
  .line.error .ts {
    color: inherit;
  }

  .placeholder {
    padding: 12px 14px;
    color: var(--text-muted);
    font-family: var(--font-sans);
  }

  .hint {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-muted);
  }
</style>
