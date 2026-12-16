<!--
  The output of the scenario run on show: what docker compose prints while
  it builds, pulls and starts, with Cancel while it runs and the result at
  the end. It stays over every screen until closed.
-->
<script lang="ts">
  import { tick } from 'svelte'
  import { scenarios } from '../scenarios.svelte'
  import Icon from './Icon.svelte'
  import Spinner from './Spinner.svelte'

  const run = $derived(scenarios.shown ? scenarios.runs[scenarios.shown] : undefined)

  let pane: HTMLPreElement | undefined = $state()
  let stick = true

  function onscroll() {
    if (!pane) return
    stick = pane.scrollHeight - pane.scrollTop - pane.clientHeight < 24
  }

  // Follows new output unless the user scrolled up to read.
  $effect(() => {
    void run?.lines.length
    if (!stick) return
    void tick().then(() => {
      if (pane) pane.scrollTop = pane.scrollHeight
    })
  })

  const title = $derived(run ? `${run.action === 'up' ? 'Up' : 'Stop'} · ${run.scenario || 'scenario'}` : '')
</script>

{#if run}
  <section class="panel" aria-label="Scenario output">
    <div class="bar">
      <span class="title">{title}</span>
      {#if run.project}<span class="muted mono small">{run.project}</span>{/if}
      {#if !run.done}
        <span class="status"><Spinner />Running…</span>
      {:else if !run.error}
        <span class="status ok">Done</span>
      {:else if run.error === 'cancelled'}
        <span class="status warn">Cancelled</span>
      {:else}
        <span class="status err">Failed</span>
      {/if}
      <div class="grow"></div>
      {#if !run.done}
        <button class="btn small" onclick={() => scenarios.cancel(run.id)}>Cancel</button>
      {/if}
      <button class="ib" aria-label="Close" title={run.done ? 'Close' : 'Hide; the run goes on'} onclick={() => scenarios.closePanel()}>
        <Icon name="close" />
      </button>
    </div>
    <pre class="out mono" bind:this={pane} {onscroll}>{run.lines.join('\n')}{#if run.done && run.error && run.error !== 'cancelled'}<span
          class="err-line">{'\n'}{run.error}</span
        >{/if}</pre>
  </section>
{/if}

<style>
  .panel {
    flex: none;
    display: flex;
    flex-direction: column;
    height: 240px;
    border-top: 1px solid var(--border);
    background: var(--bg-bar);
  }

  .bar {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 4px 8px 4px 20px;
    min-height: 40px;
    border-bottom: 1px solid var(--border);
  }

  .title {
    font-weight: 600;
    font-size: 13px;
  }

  .small {
    font-size: 12px;
  }

  .grow {
    flex: 1;
  }

  .status {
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
