<!--
  The header of a project group, the same on Containers and Projects: the
  name with its kind and state, the compose files (or the Dockerfile) with
  Copy and Open folder, and the group's actions on the right.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type { IssueCounts } from '../containers'
  import { abbreviateHome, missingWhat, relativeTo } from '../format'
  import { attempt, copyText } from '../ui.svelte'
  import Icon from './Icon.svelte'

  let {
    name,
    kind = 'compose',
    state,
    issues,
    files = [],
    workingDir = '',
    base = '',
    missing = '',
    collapse,
    extra,
    actions,
  }: {
    name: string
    // A compose project, an app Berth built from a Dockerfile, or the
    // standalone containers (no kind shown).
    kind?: 'compose' | 'dockerfile' | 'none'
    // "2 of 5 running", "stopped"; plain text after the kind.
    state: string
    // Failed and unhealthy containers, named after the state when there are any.
    issues?: IssueCounts
    // Compose files, or the Dockerfile of an app.
    files?: string[]
    workingDir?: string
    // Shows the paths relative to this folder (the repository, in the
    // Projects folder view); the tooltip and Copy keep them whole.
    base?: string
    // Which folder or file a run would miss: what, a colon, its path.
    missing?: string
    // Makes the name a collapse toggle.
    collapse?: { folded: boolean; disabled?: boolean; title?: string; ontoggle: () => void }
    // After the state on the title line (CPU and memory of a folded group).
    extra?: Snippet
    actions?: Snippet
  } = $props()

  const what = $derived(kind === 'dockerfile' ? 'Dockerfile path' : 'compose file path')

  function shown(path: string, first: boolean): string {
    if (base) {
      const rel = relativeTo(base, path)
      if (rel !== path) return rel
    }
    return abbreviateHome(first ? path : relativeTo(workingDir, path))
  }
</script>

<div class="group-head" class:folded={collapse?.folded}>
  <div class="titles">
    <div class="title-line">
      {#if collapse}
        <button
          class="toggle"
          aria-expanded={!collapse.folded}
          aria-label="{collapse.folded ? 'Expand' : 'Collapse'} {name}"
          title={collapse.title}
          disabled={collapse.disabled}
          onclick={collapse.ontoggle}
        >
          <span class="chevron"><Icon name="chevron" size={14} /></span>
          <span class="group-name">{name}</span>
        </button>
      {:else}
        <span class="group-name plain">{name}</span>
      {/if}
      <span class="muted small">
        {#if kind === 'dockerfile'}<span class="badge blue kind" title="Built from a Dockerfile by Berth">Dockerfile</span
          >{:else if kind === 'compose'}<span class="badge teal kind" title="A docker compose project">compose</span>{/if}
        {state}{#if issues?.failed}{' · '}<span class="failed-text">{issues.failed} failed</span>{/if}{#if issues?.unhealthy}{' · '}<span
            class="unhealthy-text">{issues.unhealthy} unhealthy</span
          >{/if}
      </span>
      {#if missing}<span class="badge amber" title={missing}>{missingWhat(missing)}</span>{/if}
      {@render extra?.()}
    </div>
    {#if files.length > 0 || workingDir}
      <div class="files">
        <Icon name="file" size={13} />
        {#if files.length > 0}
          {#each files as f, i (f)}
            {#if i > 0}<span>+</span>{/if}
            <!-- Cut at the start, so the file name stays in view. -->
            <span class="mono path" title={f}
              ><span class="ltr">{shown(f, i === 0)}</span></span
            >
          {/each}
          <button class="sib" aria-label="Copy {what}" title="Copy {what}" onclick={() => copyText(files.join(' '))}>
            <Icon name="copy" size={13} />
          </button>
        {:else}
          <span class="mono path" title={workingDir}><span class="ltr">{shown(workingDir, true)}</span></span>
        {/if}
        {#if workingDir}
          <button
            class="sib"
            aria-label="Open project folder"
            title="Open project folder"
            onclick={() => attempt(() => App.OpenFolder(workingDir))}
          >
            <Icon name="folder" size={13} />
          </button>
        {/if}
      </div>
    {/if}
  </div>
  {#if actions}
    <!-- One primary action that follows the state; the rest is in the menu. -->
    <div class="group-actions">
      {@render actions()}
    </div>
  {/if}
</div>

<style>
  .group-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    margin-bottom: 8px;
  }

  .group-head.folded {
    margin-bottom: 0;
  }

  .titles {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }

  .title-line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
  }

  .toggle {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-left: -4px;
    padding: 2px 6px 2px 2px;
    border: 0;
    border-radius: var(--radius-small);
    background: transparent;
    color: var(--text);
    cursor: pointer;
  }

  .toggle:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-strong);
  }

  .toggle:disabled {
    cursor: default;
  }

  .chevron {
    display: inline-flex;
    color: var(--text-muted);
    transition: transform 120ms ease;
  }

  .toggle[aria-expanded='true'] .chevron {
    transform: rotate(90deg);
  }

  .toggle:disabled .chevron {
    opacity: 0.45;
  }

  @media (prefers-reduced-motion: reduce) {
    .chevron {
      transition: none;
    }
  }

  .group-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-left: auto;
  }

  .group-name {
    font-weight: 600;
    font-size: 14px;
  }

  /* Lines up with the toggle's padding on a screen without collapse. */
  .group-name.plain {
    padding: 2px 0;
  }

  .small {
    font-size: 12px;
  }

  .kind {
    padding: 0 6px;
    font-size: 11px;
  }

  .files {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    font-size: 12px;
    color: var(--text-muted);
  }

  .files > :global(svg) {
    flex: none;
  }

  /* direction: rtl moves the ellipsis to the start; the inner span keeps the
     path itself left to right. */
  .files .path {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
    color: var(--text-secondary);
  }

  .ltr {
    direction: ltr;
    unicode-bidi: isolate;
  }
</style>
