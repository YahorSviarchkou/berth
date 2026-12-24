<script lang="ts">
  import { Events } from '@wailsio/runtime'
  import { onDestroy, onMount, untrack, type Snippet } from 'svelte'
  import { LogsLines, StreamEnded, StreamError } from '../../../bindings/events'
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type { Line } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/logs'
  import LogView from '../../lib/components/LogView.svelte'
  import { docker } from '../../lib/docker.svelte'
  import { LogBuffer, LogStream } from '../../lib/logs.svelte'
  import { toasts } from '../../lib/ui.svelte'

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
  const tails = [100, 500, 1000, 5000, allCap].map((n) => ({ value: n, label: n === allCap ? 'All' : String(n) }))

  let follow = $state(true)
  let tail = $state(500)
  // Why the stream stopped on its own, shown after the last line.
  let stoppedError = $state('')
  // The log ended because the container stopped; Follow stays on and the
  // stream starts again once the container runs.
  let ended = $state(false)
  // startedAt of the run the stream followed: a new start time means the
  // container ran again, even when its stop and start reached the details
  // screen as one change.
  let followedStart = ''

  const notice = $derived(
    stoppedError ? `Log stream stopped: ${stoppedError}` : ended ? 'Container stopped. Waiting for it to start…' : '',
  )

  const buffer = new LogBuffer<Line>(untrack(() => tail))

  type LogEvent = { gen: number } & ({ kind: 'lines'; lines: Line[] } | { kind: 'ended' } | { kind: 'error'; error: string })

  const stream = new LogStream<LogEvent>(
    () => App.FollowLogs(id, tail),
    (e) => {
      switch (e.kind) {
        case 'lines':
          buffer.append(e.lines)
          break
        case 'ended':
          stream.over()
          ended = true
          break
        case 'error':
          stream.over()
          follow = false
          stoppedError = e.error
          break
      }
    },
    (err) => toasts.error(err),
  )

  // FollowLogs sends the last `tail` lines again, so the buffer starts over.
  function startStream() {
    buffer.clear()
    stoppedError = ''
    ended = false
    followedStart = startedAt
    stream.start()
  }

  onMount(() => {
    if (follow) startStream()
    const offLines = Events.On(LogsLines, (ev) =>
      stream.receive({ kind: 'lines', gen: ev.data.gen, lines: ev.data.lines ?? [] }),
    )
    const offEnded = Events.On(StreamEnded, (ev) => {
      if (ev.data.kind === 'logs') stream.receive({ kind: 'ended', gen: ev.data.gen })
    })
    const offError = Events.On(StreamError, (ev) => {
      if (ev.data.kind === 'logs') stream.receive({ kind: 'error', gen: ev.data.gen, error: ev.data.error })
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

  onDestroy(() => stream.stop())

  function setFollow(on: boolean) {
    follow = on
    ended = false
    if (on) startStream()
    else stream.stop()
  }

  function setTail(value: number) {
    tail = value
    buffer.limit = value
    if (follow) startStream()
    else {
      buffer.trim()
      buffer.version++
    }
  }
</script>

<LogView
  {buffer}
  {follow}
  onfollow={setFollow}
  {tail}
  {tails}
  ontail={setTail}
  {notice}
  onexport={() => App.ExportLogs(id)}
  hint="Export saves the whole log as a .log file to your Downloads folder. Memory keeps the last {tail.toLocaleString('en-US')} lines."
  {heading}
/>
