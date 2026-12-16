<!--
  Creates or edits a scenario: a name, the services of one compose project
  and whether Up stops the project's other services. The services come from
  docker compose config, so a project that is fully down still lists them.
-->
<script lang="ts">
  import type { CancellablePromise } from '@wailsio/runtime'
  import { untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type { Project, Service } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import type { Scenario } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
  import { abbreviateHome } from '../format'
  import { dependencyClosure, scenarios } from '../scenarios.svelte'
  import { errorText } from '../ui.svelte'
  import Spinner from './Spinner.svelte'

  let { draft, onclose }: { draft: Scenario; onclose: () => void } = $props()

  let dialog: HTMLDialogElement | undefined = $state()
  // The draft seeds the form once; the dialog is created per draft.
  const initial = untrack(() => $state.snapshot(draft))
  const isNew = initial.id === ''
  let name = $state(initial.name)
  let project = $state<Project | null>(initial.project.name ? initial.project : null)
  const checked = new SvelteSet<string>(initial.services ?? [])
  let stopOthers = $state(initial.stopOthers)

  let services = $state<Service[] | null>(null)
  let loading = $state(false)
  let loadError = $state('')
  let saving = $state(false)
  let saveError = $state('')

  // A new scenario without a project picks one; an existing one keeps its own.
  const choices = $derived(isNew && !initial.project.name ? scenarios.projects : [])

  $effect(() => {
    if (dialog && !dialog.open) dialog.showModal()
  })

  let call: CancellablePromise<Service[] | null> | null = null

  async function load(p: Project) {
    void call?.cancel()
    loading = true
    loadError = ''
    services = null
    const c = App.ProjectServices(p)
    call = c
    try {
      const list = (await c) ?? []
      if (call !== c) return
      services = list
    } catch (err) {
      if (call !== c) return
      loadError = errorText(err)
    } finally {
      if (call === c) loading = false
    }
  }

  $effect(() => {
    if (project) void load(project)
    return () => void call?.cancel()
  })

  const known = $derived(new Set((services ?? []).map((s) => s.name)))
  // Saved services the compose files no longer define; Up skips them.
  const missing = $derived(services ? [...checked].filter((s) => !known.has(s)).sort() : [])
  const closure = $derived(dependencyClosure(services ?? [], [...checked].filter((s) => known.has(s))))
  const others = $derived((services ?? []).filter((s) => !closure.has(s.name)).map((s) => s.name))

  const canSave = $derived(!!project && name.trim() !== '' && checked.size > 0 && !saving)

  function pick(e: Event) {
    const value = (e.currentTarget as HTMLSelectElement).value
    project = choices.find((p) => p.name === value) ?? null
    checked.clear()
  }

  function toggle(svc: string, on: boolean) {
    if (on) checked.add(svc)
    else checked.delete(svc)
  }

  async function save(e: SubmitEvent) {
    e.preventDefault()
    if (!canSave || !project) return
    saving = true
    saveError = ''
    try {
      await scenarios.save({
        id: initial.id,
        name: name.trim(),
        project,
        services: [...checked].sort(),
        stopOthers,
      })
      close()
    } catch (err) {
      saveError = errorText(err)
    } finally {
      saving = false
    }
  }

  function close() {
    if (dialog?.open) dialog.close()
    onclose()
  }
</script>

<dialog class="confirm editor" bind:this={dialog} oncancel={close} aria-labelledby="scenario-editor-title">
  <form onsubmit={save}>
    <h2 id="scenario-editor-title">{isNew ? 'New scenario' : 'Edit scenario'}</h2>

    <label class="field">
      <span>Name</span>
      <!-- svelte-ignore a11y_autofocus -->
      <input class="input" bind:value={name} placeholder="Auth only" autofocus maxlength="80" />
    </label>

    {#if choices.length > 0 || !project}
      <label class="field">
        <span>Project</span>
        <select class="input" value={project?.name ?? ''} onchange={pick}>
          <option value="" disabled>Choose a compose project</option>
          {#each choices as p (p.name)}
            <option value={p.name}>{p.name}</option>
          {/each}
        </select>
      </label>
      {#if choices.length === 0}
        <p class="hint">No compose projects yet: start one once, then save its scenarios.</p>
      {/if}
      <!-- TODO(discuss): a project that never ran under this Docker has no group to pick; should the editor also open a compose file? -->
    {:else}
      <p class="project">
        <span class="label">Project</span>
        <span class="mono">{project.name}</span>
        {#if project.workingDir}<span class="mono path" title={project.workingDir}>{abbreviateHome(project.workingDir)}</span>{/if}
      </p>
    {/if}

    {#if project}
      <div class="field">
        <span>Services</span>
        <div class="services">
          {#if loading}
            <div class="state"><Spinner />Reading the compose files…</div>
          {:else if loadError}
            <div class="state error">
              {loadError}
              <button type="button" class="btn small" onclick={() => project && load(project)}>Retry</button>
            </div>
          {:else if services && services.length === 0}
            <div class="state">The compose files define no services.</div>
          {/if}
          {#each services ?? [] as s (s.name)}
            {@const on = checked.has(s.name)}
            <label class="svc">
              <input type="checkbox" checked={on} onchange={(e) => toggle(s.name, e.currentTarget.checked)} />
              <span class="mono">{s.name}</span>
              {#if !on && closure.has(s.name)}
                <span class="badge blue" title="Started because a checked service depends on it">dependency</span>
              {/if}
              {#each s.profiles ?? [] as p (p)}
                <span class="badge grey" title="Behind the profile {p}; Up starts it by name">{p}</span>
              {/each}
            </label>
          {/each}
          {#each missing as m (m)}
            <label class="svc">
              <input type="checkbox" checked onchange={(e) => toggle(m, e.currentTarget.checked)} />
              <span class="mono">{m}</span>
              <span class="badge amber">missing</span>
            </label>
          {/each}
        </div>
        {#if missing.length > 0}
          <p class="warning">
            {missing.length === 1 ? 'This service is' : 'These services are'} no longer in the compose files and will be
            skipped on Up. Untick to drop.
          </p>
        {/if}
      </div>

      <label class="ack">
        <input type="checkbox" bind:checked={stopOthers} />Stop the other services
      </label>
      <p class="hint">
        {#if stopOthers && services && checked.size > 0}
          {others.length > 0 ? `After Up, stops ${others.join(', ')}.` : 'Every service of the project is in use; nothing to stop.'}
        {:else}
          After Up, stop the project's services that are not in the scenario and not needed by it.
        {/if}
      </p>
    {/if}

    {#if saveError}<p class="warning">{saveError}</p>{/if}

    <div class="actions">
      <button type="button" class="btn" onclick={close}>Cancel</button>
      <button type="submit" class="btn primary" disabled={!canSave}>{isNew ? 'Save scenario' : 'Save'}</button>
    </div>
  </form>
</dialog>

<style>
  dialog.editor {
    width: min(560px, calc(100vw - 48px));
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 12px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .input {
    height: 32px;
    padding: 0 10px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-input);
    color: var(--text);
    font: 13px var(--font-sans);
  }

  .input:focus {
    outline: none;
    border-color: var(--accent);
  }

  .project {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 8px;
  }

  .project .label {
    font-size: 12px;
    color: var(--text-muted);
  }

  .project .mono {
    color: var(--text);
    font-size: 12px;
  }

  .project .path {
    color: var(--text-muted);
    overflow-wrap: anywhere;
  }

  .services {
    display: flex;
    flex-direction: column;
    max-height: 280px;
    overflow: auto;
    padding: 4px 0;
    border: 1px solid var(--border);
    border-radius: var(--radius-control);
    background: var(--bg-code);
  }

  .svc {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 5px 12px;
    color: var(--text);
    font-size: 12px;
    cursor: pointer;
  }

  .svc:hover {
    background: var(--bg-row-hover);
  }

  .svc input,
  .ack input {
    accent-color: var(--accent);
  }

  .svc .badge {
    padding: 0 6px;
    font-size: 11px;
  }

  .state {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .state.error {
    color: var(--error-text);
  }

  .hint {
    margin-top: -6px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .warning {
    margin-top: 8px;
    font-size: 12px;
  }
</style>
