<script lang="ts">
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import Command from '../../lib/components/Command.svelte'
  import Icon from '../../lib/components/Icon.svelte'
  import { middleEllipsis, shellQuote } from '../../lib/format'
  import { attempt } from '../../lib/ui.svelte'

  let {
    id,
    name,
    rootFs,
    rootFsNote,
    workingDir,
    running,
  }: { id: string; name: string; rootFs: string; rootFsNote: string; workingDir: string; running: boolean } = $props()

  // The working directory usually holds what is worth copying out.
  const copyFrom = $derived(workingDir || '/')

  const shells = ['sh', 'bash', 'ash'] as const
  let shell: (typeof shells)[number] = $state('sh')
</script>

<div class="access">
  <section class="card box">
    <div class="title"><span class="icon"><Icon name="term" size={18} /></span><h2>Shell</h2></div>
    <p>Opens an interactive shell inside the running container in your default terminal.</p>
    <div class="shells" role="group" aria-label="Shell">
      {#each shells as s (s)}
        <button class:active={shell === s} aria-pressed={shell === s} onclick={() => (shell = s)}>{s}</button>
      {/each}
    </div>
    <Command text="docker exec -it {name} {shell}" size={13} />
    <div class="row">
      <button
        class="btn primary"
        disabled={!running}
        title={running ? undefined : 'Start the container first'}
        onclick={() => attempt(() => App.OpenTerminal(id, shell))}
      >
        <Icon name="term" size={14} />Open in terminal
      </button>
    </div>
  </section>

  <section class="card box">
    <div class="title"><span class="icon"><Icon name="folder" size={18} /></span><h2>Files</h2></div>
    <!-- Go explains a missing path, or one that is not on this machine. -->
    <p>{rootFsNote || 'Container root filesystem on the host. Reading it needs root rights.'}</p>
    {#if rootFs}
      <Command text={rootFs} display={middleEllipsis(rootFs, 56)} copyLabel="Copy path" />
    {/if}
    <div class="hint">Copy a folder out without root</div>
    <Command text="docker cp {shellQuote(`${name}:${copyFrom}`)} ./{name}" />
  </section>
</div>

<style>
  .access {
    display: flex;
    flex-wrap: wrap;
    gap: 16px;
    align-items: flex-start;
  }

  .box {
    flex: 1 1 440px;
    gap: 12px;
    padding: 18px;
  }

  .title {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .icon {
    display: inline-flex;
    color: var(--text-secondary);
  }

  h2 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
  }

  p {
    margin: 0;
    font-size: 13px;
    line-height: 1.5;
    color: var(--text-muted);
  }

  .shells {
    display: flex;
    gap: 6px;
  }

  .shells button {
    height: 28px;
    padding: 0 10px;
    border-radius: var(--radius-control);
    border: 1px solid var(--border-control);
    background: transparent;
    color: var(--text-secondary);
    font: 500 12px var(--font-mono);
    cursor: pointer;
  }

  .shells button.active {
    border-color: var(--accent);
    background: var(--bg-selected);
    color: var(--text-strong);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  .hint {
    font-size: 12px;
    color: var(--text-muted);
    margin-top: 4px;
  }
</style>
