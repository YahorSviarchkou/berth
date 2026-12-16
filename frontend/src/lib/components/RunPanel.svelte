<!--
  The output of the run on show (a scenario, Up all, a Dockerfile app):
  what docker compose prints while it builds, pulls and starts, with Cancel
  while it runs and the result at the end. It stays over every screen until closed, and folds to its bar.
-->
<script lang="ts">
  import { tick } from 'svelte'
  import { collapseRepeats, runTitle, scenarios } from '../scenarios.svelte'
  import Icon from './Icon.svelte'
  import Spinner from './Spinner.svelte'

  const run = $derived(scenarios.shown ? scenarios.runs[scenarios.shown] : undefined)
  const text = $derived.by(() => {
    void scenarios.linesVersion
    return run ? collapseRepeats(scenarios.linesOf(run.id)).join('\n') : ''
  })

  let pane: HTMLPreElement | undefined = $state()
  let stick = true
  let followed = ''

  function onscroll() {
    if (!pane) return
    stick = pane.scrollHeight - pane.scrollTop - pane.clientHeight < 24
  }

  // Follows new output unless the user scrolled up to read; a new run
  // starts at its end again.
  $effect(() => {
    void text
    const id = run?.id ?? ''
    if (id !== followed) {
      followed = id
      stick = true
    }
    if (!stick || scenarios.panelCollapsed) return
    void tick().then(() => {
      if (pane) pane.scrollTop = pane.scrollHeight
    })
  })

  const status = $derived.by(() => {
    if (!run) return { text: '', tone: '' }
    if (!run.done) return { text: run.cancelling ? 'Cancelling…' : 'Running…', tone: 'busy' }
    if (run.error === 'cancelled') return { text: 'Cancelled', tone: 'warn' }
    if (run.error) return { text: 'Failed', tone: 'err' }
    return { text: run.cancelling ? 'Done: it finished before the cancel' : 'Done', tone: 'ok' }
  })
</script>

{#if run}
  <section class="panel" class:collapsed={scenarios.panelCollapsed} aria-label="Run output">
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
      <pre class="out mono" bind:this={pane} {onscroll}>{text}{#if run.done && run.error && run.error !== 'cancelled'}<span
            class="err-line">{text ? '\n' : ''}{run.error}</span
          >{/if}</pre>
    {/if}
  </section>
{/if}

<style>
  .panel {
    flex: none;
    display: flex;
    flex-direction: column;
    height: min(240px, 35vh);
    min-height: 0;
    border-top: 1px solid var(--border);
    background: var(--bg-bar);
  }

  .panel.collapsed {
    height: auto;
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

  .err-line {
    color: var(--error-text);
  }
</style>
