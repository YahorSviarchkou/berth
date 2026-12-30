<!--
  A log: the toolbar, the pane with virtual rows, and the hint under it. The
  Logs tab of a container and the logs of a project fill it from their own
  streams.
-->
<script lang="ts" generics="L extends LogLine">
  import { onDestroy, untrack, type Snippet } from 'svelte'
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import { formatLogTime } from '../format'
  import type { LogBuffer, LogLine } from '../logs.svelte'
  import { attempt, copyText, layout, toasts } from '../ui.svelte'
  import Icon from './Icon.svelte'
  import SearchBox from './SearchBox.svelte'

  type Label = { text: string; color: string; title: string }

  let {
    buffer,
    follow,
    onfollow,
    tail,
    tails,
    ontail,
    unit = 'lines',
    unitTitle,
    only = null,
    label,
    labelWidth = 0,
    keepPlace = false,
    head = '',
    notice = '',
    placeholder = '',
    onexport,
    exportDisabled = '',
    hint,
    heading,
    side,
  }: {
    buffer: LogBuffer<L>
    follow: boolean
    onfollow: (on: boolean) => void
    tail: number
    tails: { value: number; label: string }[]
    ontail: (value: number) => void
    // What the tail counts, after its select.
    unit?: string
    unitTitle?: string
    // A filter beside the text one; key names it, see LogBuffer.select.
    only?: { key: string; test: (l: L) => boolean } | null
    // Who wrote a line, in a column of labelWidth characters.
    label?: (l: L) => Label | null
    labelWidth?: number
    // The line at the top stays there while older ones are dropped or the
    // filter changes, unless the pane follows the newest line.
    keepPlace?: boolean
    // Notes before the first and after the last line.
    head?: string
    notice?: string
    // Shown while the buffer is empty.
    placeholder?: string
    // Writes the file and returns its path.
    onexport: () => Promise<string>
    // Why there is nothing to export; empty when there is.
    exportDisabled?: string
    hint: string
    // Names the log in full screen, where the screen around it is hidden.
    heading?: Snippet
    // A column on the left of the pane.
    side?: Snippet
  } = $props()

  const rowHeight = 20
  const overscan = 20

  let timestamps = $state(false)
  let filter = $state('')
  let exporting = $state(false)
  let savedPath = $state('')

  let pane: HTMLDivElement | undefined = $state()
  let scrollTop = $state(0)
  let viewport = $state(0)
  let stick = true
  // The buffer's resets the pane has seen.
  let resets = 0
  // The line at the top of the pane and how far it is scrolled out.
  let top = { seq: 0, offset: 0 }

  const fullScreen = $derived(layout.logsFullScreen)

  onDestroy(() => {
    layout.logsFullScreen = false
  })

  // Toggling only changes the layout around the pane: the stream goes on.
  function toggleFullScreen() {
    layout.logsFullScreen = !layout.logsFullScreen
  }

  function onKey(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !fullScreen || e.defaultPrevented) return
    // In the filter, Esc clears the text first, as it does outside full screen.
    if (e.target instanceof HTMLInputElement && e.target.type === 'search' && e.target.value) {
      e.preventDefault()
      e.target.value = ''
      e.target.dispatchEvent(new Event('input', { bubbles: true }))
      return
    }
    e.preventDefault()
    layout.logsFullScreen = false
  }

  const view = $derived.by(() => {
    void buffer.version
    const q = filter.trim().toLowerCase()
    const text = q ? (l: L) => l.text.toLowerCase().includes(q) : null
    const also = only?.test
    const test = text && also ? (l: L) => also(l) && text(l) : (text ?? also ?? null)
    return { list: buffer.select(`${only?.key ?? ''}\n${q}`, test) }
  })

  // Rows before the first line.
  const lead = $derived(head ? 1 : 0)

  const range = $derived.by(() => {
    const n = view.list.length
    const first = scrollTop / rowHeight - lead
    const start = Math.min(n, Math.max(0, Math.floor(first) - overscan))
    const end = Math.min(n, Math.ceil(first + viewport / rowHeight) + overscan)
    return { start, end: Math.max(start, end) }
  })

  const shown = $derived(view.list.slice(range.start, range.end))

  // Monospace text, so the widest line sets the scroll width without measuring.
  const width = $derived.by(() => {
    void buffer.version
    return `calc(${buffer.maxLen + (timestamps ? 25 : 0) + (label ? labelWidth + 2 : 0)}ch + 28px)`
  })

  function onScroll() {
    if (!pane) return
    const up = pane.scrollTop < scrollTop
    const below = pane.scrollHeight - pane.clientHeight - pane.scrollTop
    scrollTop = pane.scrollTop
    // Any way up lets go of the newest line: a touchpad moves by a pixel or
    // two at a time. Back near the end holds it again. A pane that is not at
    // the end only because lines were added keeps what it did.
    if (below < 1.5) stick = true
    else if (up) stick = false
    else if (below <= rowHeight * 2) stick = true
    const i = Math.max(0, Math.floor(scrollTop / rowHeight) - lead)
    top = { seq: view.list[i]?.seq ?? 0, offset: scrollTop - (i + lead) * rowHeight }
  }

  // The first line of list from seq on.
  function indexOf(list: L[], seq: number): number {
    let lo = 0
    let hi = list.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      if (list[mid].seq < seq) lo = mid + 1
      else hi = mid
    }
    return lo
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
    void lead
    if (buffer.resets !== resets) {
      resets = buffer.resets
      stick = true
    }
    if (!pane) return
    // The user scrolled and the event is still to come: it says where to.
    // A list that got shorter moves the pane too, to its end. Untracked, or
    // each step of a scroll would run this and take the pane back.
    const atEnd = pane.scrollTop + pane.clientHeight >= pane.scrollHeight - 1
    if (pane.scrollTop !== untrack(() => scrollTop) && !atEnd) return
    if (follow && stick) {
      pane.scrollTop = pane.scrollHeight
      scrollTop = pane.scrollTop
    } else if (keepPlace && view.list.length > 0) {
      const at = (indexOf(view.list, top.seq) + lead) * rowHeight + top.offset
      if (Math.abs(pane.scrollTop - at) >= 1) {
        pane.scrollTop = at
        scrollTop = pane.scrollTop
      }
    }
  })

  function levelClass(level: string): string {
    const l = level.toUpperCase()
    if (l === 'WARN' || l === 'WARNING') return 'warn'
    if (l === 'ERROR' || l === 'ERR' || l === 'FATAL' || l === 'CRITICAL' || l === 'PANIC') return 'error'
    return ''
  }

  function lineText(l: L): string {
    const from = label?.(l)
    const text = timestamps && !l.mark ? `${formatLogTime(l.time)}  ${l.text}` : l.text
    return from ? `${from.text.padEnd(labelWidth)} | ${text}` : text
  }

  function copyVisible() {
    const list = view.list
    if (list.length === 0) return
    void copyText(list.map(lineText).join('\n'), `Copied ${list.length} ${list.length === 1 ? 'line' : 'lines'}`)
  }

  async function exportLog() {
    exporting = true
    try {
      savedPath = await onexport()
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
  <div class="bar" class:tight={!!side}>
    {#if fullScreen && heading}
      <div class="heading">{@render heading()}</div>
    {/if}
    <SearchBox bind:value={filter} placeholder="Filter text" label="Filter logs" compact />
    <label class="check">
      <input type="checkbox" checked={follow} onchange={(e) => onfollow(e.currentTarget.checked)} />Follow
    </label>
    <label class="check"><input type="checkbox" bind:checked={timestamps} />Timestamps</label>
    <div class="grow"></div>
    <label class="last" title={unitTitle}>
      Last
      <select aria-label="Number of lines" value={tail} onchange={(e) => ontail(Number(e.currentTarget.value))}>
        {#each tails as t (t.value)}
          <option value={t.value}>{t.label}</option>
        {/each}
      </select>
      {unit}
    </label>
    <button class="btn" disabled={view.list.length === 0} onclick={copyVisible}><Icon name="copy" size={14} />Copy</button>
    <button class="btn" disabled={exporting || !!exportDisabled} title={exportDisabled || undefined} onclick={exportLog}><Icon name="download" size={14} />Export .log</button>
    <button
      class="btn"
      aria-label={fullScreen ? 'Exit full screen' : 'Expand logs to full screen'}
      title={fullScreen ? 'Exit full screen (Esc)' : 'Expand logs to full screen'}
      onclick={toggleFullScreen}
    >
      <Icon name={fullScreen ? 'collapse' : 'expand'} size={14} />{fullScreen ? 'Exit full screen' : 'Expand'}
    </button>
  </div>

  <div class="body">
    {@render side?.()}
    <div class="pane mono" bind:this={pane} onscroll={onScroll}>
      {#if view.list.length === 0}
        <div class="placeholder">
          {#if buffer.length > 0 && !placeholder}No lines match the filter.{:else if notice}{notice}{:else if placeholder}{placeholder}{:else if follow}Waiting
            for log lines…{:else}Follow is off.{/if}
        </div>
      {:else}
        {@const extra = notice ? 1 : 0}
        <div class="sizer" style:height="{(view.list.length + lead + extra) * rowHeight + 24}px" style:min-width={width}>
          {#if head}
            <div class="line stopped" style:top="12px">{head}</div>
          {/if}
          <div class="rows" style:transform="translateY({(range.start + lead) * rowHeight}px)">
            {#each shown as l}
              {@const from = label?.(l)}
              <div class="line {levelClass(l.level)}" class:mark={l.mark}>{#if from}<span
                  class="from"
                  style:width="{labelWidth + 1}ch"
                  style:color={from.color}
                  title={from.title}>{from.text}</span>{/if}{#if timestamps && !l.mark}<span class="ts">{formatLogTime(l.time)}</span>{/if}{l.text}</div>
            {/each}
          </div>
          {#if notice}
            <div class="line stopped" style:top="{12 + (view.list.length + lead) * rowHeight}px">{notice}</div>
          {/if}
        </div>
      {/if}
    </div>
  </div>

  <div class="hint" class:hidden={fullScreen}>
    {#if savedPath}
      Saved to <span class="mono">{savedPath}</span>
      <button class="sib" aria-label="Copy path" title="Copy path" onclick={() => copyText(savedPath)}><Icon name="copy" size={13} /></button>
      <button class="sib" aria-label="Show in folder" title="Show in folder" onclick={() => attempt(() => App.ShowFile(savedPath))}><Icon name="folder" size={13} /></button>
    {:else}
      {hint}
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

  /* With the longer texts the search gives way, so the buttons stay on one
     row at the minimum window width. */
  .bar.tight > :global(.search) {
    flex: 100 1 180px;
    max-width: 280px;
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

  .body {
    flex: 1 1 0;
    display: flex;
    gap: 10px;
    min-height: 100px;
  }

  .pane {
    flex: 1 1 0;
    min-width: 0;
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

  /* The name stays in view while a long line scrolls sideways. */
  .from {
    position: sticky;
    left: 0;
    display: inline-block;
    box-sizing: content-box;
    height: 20px;
    /* The other half of the gap is in the width: WebKit rounds ch down. */
    padding-right: 1ch;
    overflow: hidden;
    text-overflow: ellipsis;
    vertical-align: top;
    background: var(--bg-code);
  }

  .line.mark {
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
