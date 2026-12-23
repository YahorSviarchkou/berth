<!--
  The output of the run on show (a scenario, Up all, a Dockerfile app):
  what docker compose prints while it builds, pulls and starts, with Cancel
  while it runs and the result at the end. It stays over every screen until closed, and folds to its bar.
  Its top edge resizes it, and Expand gives it the room of the screen.
-->
<script lang="ts">
  import { minPanelHeight, panelSize } from '../runpanel.svelte'
  import { collapseRepeats, runTitle, scenarios } from '../scenarios.svelte'
  import Icon from './Icon.svelte'
  import Spinner from './Spinner.svelte'

  const run = $derived(scenarios.shown ? scenarios.runs[scenarios.shown] : undefined)
  const text = $derived.by(() => {
    void scenarios.linesVersion
    return run ? collapseRepeats(scenarios.linesOf(run.id)).join('\n') : ''
  })

  let panel: HTMLElement | undefined = $state()
  let pane: HTMLPreElement | undefined = $state()
  let stick = true
  let followed = ''
  // Where the user scrolled to, for when they do not follow the end.
  let place = 0
  // The position settle() left, or -1 once the user scrolled away from it.
  let settled = -1
  // The height of the pane at the last settle().
  let height = 0

  function onscroll() {
    // A pane that changes height moves the text by itself; that is not the
    // user, and the observer below is about to settle it.
    if (!pane || pane.clientHeight !== height || Math.abs(pane.scrollTop - settled) < 1) return
    settled = -1
    place = pane.scrollTop
    stick = pane.scrollHeight - pane.scrollTop - pane.clientHeight < 24
  }

  function settle() {
    if (!pane) return
    pane.scrollTop = stick ? pane.scrollHeight : place
    settled = pane.scrollTop
    height = pane.clientHeight
  }

  // Follows new output unless the user scrolled up to read; a new run
  // starts at its end again.
  $effect(() => {
    void text
    void run?.error
    const id = run?.id ?? ''
    if (id !== followed) {
      followed = id
      stick = true
    }
    if (stick || settled >= 0) settle()
  })

  // Resizing, expanding and unfolding keep the end or the user's place.
  $effect(() => {
    if (!pane) return
    const ro = new ResizeObserver(settle)
    ro.observe(pane)
    return () => ro.disconnect()
  })

  let drag: { y: number; from: number; before: number | null; moved: boolean } | null = $state(null)

  function onpointerdown(e: PointerEvent & { currentTarget: HTMLElement }) {
    if (e.button !== 0) return
    e.currentTarget.setPointerCapture(e.pointerId)
    drag = { y: e.clientY, from: panelSize.current, before: panelSize.height, moved: false }
  }

  function onpointermove(e: PointerEvent) {
    if (!drag) return
    const up = drag.y - e.clientY
    // A click or a double click that slips by a pixel is not a drag.
    if (!drag.moved && Math.abs(up) < 3) return
    drag.moved = true
    panelSize.resize(drag.from + up, drag.before)
  }

  // Fires after pointerup and pointercancel alike.
  function onlostpointercapture() {
    if (drag?.moved) panelSize.save()
    drag = null
  }

  function onedgekey(e: KeyboardEvent) {
    const now = panelSize.current
    let to: number
    if (e.key === 'ArrowUp') to = now + 20
    else if (e.key === 'ArrowDown') to = now - 20
    else if (e.key === 'Home') to = minPanelHeight
    else if (e.key === 'End') to = panelSize.room
    else return
    e.preventDefault()
    if (to > now && panelSize.fills) return
    panelSize.resize(to, panelSize.height)
    panelSize.save()
  }

  // Esc restores the panel from anywhere in it, and with the focus nowhere:
  // a click on the bar, or Cancel going away under it, leaves it there.
  function onkeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || e.defaultPrevented) return
    if (!run || scenarios.panelCollapsed || !panelSize.fills) return
    const at = document.activeElement
    if (at && at !== document.body && !panel?.contains(at)) return
    if (document.querySelector('dialog[open]')) return
    e.preventDefault()
    panelSize.restore()
  }

  const status = $derived.by(() => {
    if (!run) return { text: '', tone: '' }
    if (!run.done) return { text: run.cancelling ? 'Cancelling…' : 'Running…', tone: 'busy' }
    if (run.error === 'cancelled') return { text: 'Cancelled', tone: 'warn' }
    if (run.error) return { text: 'Failed', tone: 'err' }
    return { text: run.cancelling ? 'Done: it finished before the cancel' : 'Done', tone: 'ok' }
  })
</script>

<svelte:window {onkeydown} />

{#if run}
  <section
    class="panel"
    class:collapsed={scenarios.panelCollapsed}
    aria-label="Run output"
    bind:this={panel}
    style:flex-basis={scenarios.panelCollapsed ? undefined : `${panelSize.current}px`}
  >
    {#if !scenarios.panelCollapsed}
      <!-- A separator that can be moved is a control: it takes focus and keys. -->
      <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
      <div
        class="edge"
        class:dragging={drag !== null}
        role="separator"
        aria-orientation="horizontal"
        aria-label="Resize the output"
        aria-valuenow={panelSize.current}
        aria-valuemin={minPanelHeight}
        aria-valuemax={panelSize.room}
        tabindex="0"
        {onpointerdown}
        {onpointermove}
        {onlostpointercapture}
        ondblclick={() => panelSize.toggle()}
        onkeydown={onedgekey}
      ></div>
    {/if}
    <div class="bar">
      <button
        class="sib fold"
        aria-expanded={!scenarios.panelCollapsed}
        aria-label={scenarios.panelCollapsed ? 'Show the output' : 'Fold the output'}
        title={scenarios.panelCollapsed ? 'Show the output' : 'Fold the output'}
        onclick={() => (scenarios.panelCollapsed = !scenarios.panelCollapsed)}
      >
        <Icon name="chevron" size={14} />
      </button>
      <span class="title" title={runTitle(run)}>{runTitle(run)}</span>
      {#if run.project}<span class="muted mono small project">{run.project}</span>{/if}
      <span class="status {status.tone}">
        {#if status.tone === 'busy'}<Spinner />{/if}{status.text}
      </span>
      <div class="grow"></div>
      {#if !scenarios.panelCollapsed}
        <button
          class="ib"
          aria-label={panelSize.fills ? 'Restore the height' : 'Expand the output'}
          title={panelSize.fills ? 'Restore the height (Esc)' : 'Expand the output'}
          onclick={() => panelSize.toggle()}
        >
          <Icon name={panelSize.fills ? 'collapse' : 'expand'} size={14} />
        </button>
      {/if}
      {#if !run.done}
        <button class="btn small" disabled={run.cancelling} onclick={() => scenarios.cancel(run.id)}>
          {run.cancelling ? 'Cancelling…' : 'Cancel'}
        </button>
      {/if}
      <button
        class="ib"
        aria-label={run.done ? 'Close' : 'Hide the output'}
        title={run.done ? 'Close' : 'Hide; the run goes on'}
        onclick={() => scenarios.closePanel()}
      >
        <Icon name="close" />
      </button>
    </div>
    {#if !scenarios.panelCollapsed}
      <!-- Focusable, so the keyboard can scroll it in WebKitGTK too. -->
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <pre class="out mono" tabindex="0" bind:this={pane} {onscroll}>{text}{#if run.done && run.error && run.error !== 'cancelled'}<span
            class="err-line">{text ? '\n' : ''}{run.error}</span
          >{/if}</pre>
    {/if}
  </section>
{/if}

<style>
  .panel {
    position: relative;
    /* Shrinks with the window before the new room is measured. */
    flex: 0 1 auto;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    min-height: 0;
    border-top: 1px solid var(--border);
    background: var(--bg-bar);
  }

  .panel.collapsed {
    flex: none;
  }

  /* Lies half over the screen and half over the bar's padding. */
  .edge {
    position: absolute;
    z-index: 1;
    top: -5px;
    left: 0;
    right: 0;
    height: 8px;
    cursor: ns-resize;
    touch-action: none;
    user-select: none;
    outline: none;
  }

  .edge::after {
    content: '';
    position: absolute;
    top: 3px;
    left: 0;
    right: 0;
    height: 2px;
  }

  .edge:hover::after,
  .edge.dragging::after,
  .edge:focus-visible::after {
    background: var(--accent);
  }

  .bar {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 4px 8px 4px 12px;
    min-height: 40px;
    min-width: 0;
  }

  .panel:not(.collapsed) .bar {
    border-bottom: 1px solid var(--border);
  }

  .fold {
    transition: transform 120ms ease;
  }

  .fold[aria-expanded='true'] {
    transform: rotate(90deg);
  }

  @media (prefers-reduced-motion: reduce) {
    .fold {
      transition: none;
    }
  }

  .title {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
    font-size: 13px;
  }

  .project {
    flex: none;
  }

  .small {
    font-size: 12px;
  }

  .grow {
    flex: 1;
  }

  .status {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .status.ok {
    color: var(--badge-green);
  }

  .status.warn {
    color: var(--warn-text);
  }

  .status.err {
    color: var(--error-text);
  }

  .out {
    flex: 1;
    min-height: 0;
    margin: 0;
    padding: 8px 20px;
    overflow: auto;
    background: var(--bg-code);
    color: var(--text-code);
    font-size: 12px;
    line-height: 20px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .out:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }

  .err-line {
    color: var(--error-text);
  }
</style>
