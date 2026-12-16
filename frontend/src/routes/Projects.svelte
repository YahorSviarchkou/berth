<!--
  The launchpad for everything Berth can start, also while nothing of it
  runs: compose projects with their scenarios, and Dockerfile apps. Open…
  (or a file dropped onto the window) adds a compose file or a Dockerfile.
-->
<script lang="ts">
  import type { Project } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import type { Scenario } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
  import AppMenu from '../lib/components/AppMenu.svelte'
  import Icon from '../lib/components/Icon.svelte'
  import ProjectMenu from '../lib/components/ProjectMenu.svelte'
  import Spinner from '../lib/components/Spinner.svelte'
  import { isRunning } from '../lib/containers'
  import { abbreviateHome } from '../lib/format'
  import { projects } from '../lib/projects.svelte'
  import { scenarios, serviceStates } from '../lib/scenarios.svelte'

  // A file edited by hand or a failed first load shows up when the screen
  // opens.
  $effect(() => {
    void scenarios.load()
    void projects.load()
  })

  const composeProjects = $derived(projects.compose)
  const loaded = $derived(scenarios.loaded && projects.loaded)
  const loadError = $derived(scenarios.error || projects.error)

  // How many of the scenario's services run, and how many have no
  // container at all (never created, or no longer in the compose files).
  function counts(sc: Scenario): { known: number; up: number; missing: number } {
    const states = serviceStates(sc.project.name)
    let known = 0
    let up = 0
    for (const s of sc.services ?? []) {
      const st = states.get(s)
      if (st === undefined) continue
      known++
      if (isRunning(st)) up++
    }
    return { known, up, missing: (sc.services ?? []).length - known }
  }

  // "2 of 5 running", "down", "not created".
  function projectState(name: string): { text: string; up: number; total: number } {
    const cs = projects.containersOf(name)
    const up = cs.filter((c) => isRunning(c.state)).length
    if (cs.length === 0) return { text: 'Not created', up, total: 0 }
    if (up === 0) return { text: 'Stopped', up, total: cs.length }
    return { text: cs.length === 1 ? 'Running' : `${up} of ${cs.length} running`, up, total: cs.length }
  }

  function files(p: Project): string {
    const list = p.configFiles ?? []
    return list.length > 0 ? list.map((f) => abbreviateHome(f)).join(' + ') : abbreviateHome(p.workingDir)
  }

  function reload() {
    void scenarios.load()
    void projects.load()
  }

  const upAllTitle = 'docker compose up -d: the services without a profile, and COMPOSE_PROFILES; stops nothing'
</script>

<div class="toolbar">
  <span class="muted lead">Everything Berth can start, also while nothing of it runs.</span>
  <div class="grow"></div>
  <button class="btn" disabled={projects.opening} title="Open a compose file or a Dockerfile" onclick={() => projects.open()}>
    {#if projects.opening}<Spinner />{:else}<Icon name="file" size={14} />{/if}Open…
  </button>
  <button class="btn" onclick={() => scenarios.create(null)}><Icon name="plus" size={14} />New scenario…</button>
</div>

<main>
  {#if loadError}
    <div class="load-error">
      <span>Could not load projects: {loadError}</span>
      <button class="btn small" onclick={reload}>Retry</button>
    </div>
  {/if}

  {#if loaded && !loadError && composeProjects.length === 0 && projects.apps.length === 0}
    <div class="empty">
      Nothing here yet. Open a compose file or a Dockerfile, or drop one onto the window.<br />
      Compose projects that run on Docker show here too, with their scenarios.
    </div>
  {/if}

  {#if composeProjects.length > 0}
    <h2 class="kind">Compose projects</h2>
  {/if}
  {#each composeProjects as p (p.name)}
    {@const busy = scenarios.busy(p.name)}
    {@const items = scenarios.of(p.name)}
    {@const st = projectState(p.name)}
    <section>
      <div class="head">
        <span class="name-col">
          <span class="group-name" title={p.name}>{p.name}</span>
          <span class="muted small">{st.text}</span>
        </span>
        <span class="mono path" title={(p.configFiles ?? []).join('\n') || p.workingDir}>{files(p)}</span>
        <div class="actions">
          <button class="btn primary-action" disabled={busy} title={busy ? 'A run of this project is going' : upAllTitle} onclick={() => scenarios.upAll(p)}>
            <Icon name="play" size={14} />Up all
          </button>
          <ProjectMenu project={p} created={st.total > 0} />
        </div>
      </div>

      {#if items.length > 0}
        <div class="scroll-x">
          <table class="t">
            <thead>
              <tr>
                <th scope="col" style:width="26%">Scenario</th>
                <th scope="col" style:width="38%">Services</th>
                <th scope="col" style:width="16%">Running</th>
                <th scope="col" style:width="20%" class="right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {#each items as sc (sc.id)}
                {@const services = sc.services ?? []}
                {@const n = counts(sc)}
                <tr>
                  <th scope="row">
                    <div class="name-cell">
                      <span class="name" title={sc.name}>{sc.name}</span>
                      {#if sc.stopOthers}
                        <span class="badge grey tag" title="Up first stops the project's other services">stops others</span>
                      {/if}
                    </div>
                  </th>
                  <td class="mono ellipsis services" title={services.join(', ')}>{services.join(', ')}</td>
                  <td>
                    {#if n.known === 0}
                      <span class="muted" title="None of its services has a container yet">Not created</span>
                    {:else}
                      <span class:muted={n.up === 0}>{n.up} of {n.known}</span>
                    {/if}
                    {#if n.missing > 0 && n.known > 0}
                      <span class="missing" title="No container yet, or no longer in the compose files">· {n.missing} missing</span>
                    {/if}
                  </td>
                  <td class="right">
                    <button class="ib start" aria-label="Up {sc.name}" title={sc.stopOthers ? 'Stop the others, then up' : 'Up'} disabled={busy} onclick={() => scenarios.up(sc)}>
                      <Icon name="play" />
                    </button>
                    <button
                      class="ib"
                      aria-label="Stop {sc.name}"
                      title={n.up === 0 ? 'None of its services runs' : "Stop the scenario's services"}
                      disabled={busy || n.up === 0}
                      onclick={() => scenarios.stop(sc)}
                    >
                      <Icon name="stop" />
                    </button>
                    <button class="ib" aria-label="Edit {sc.name}" title="Edit" onclick={() => scenarios.edit(sc)}>
                      <Icon name="edit" />
                    </button>
                    <button class="ib del" aria-label="Delete {sc.name}" title="Delete" onclick={() => scenarios.remove(sc)}>
                      <Icon name="trash" />
                    </button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>
  {/each}

  {#if projects.apps.length > 0}
    <h2 class="kind">Dockerfile apps</h2>
  {/if}
  {#each projects.apps as app (app.id)}
    {@const st = projectState(app.name)}
    {@const busy = scenarios.busy(app.name)}
    <!-- One primary action that follows the state, as on Containers; the rest is in the menu. -->
    {@const primary =
      st.total === 0
        ? { label: 'Build & Run', icon: 'build' as const, action: 'app-up' as const, title: 'Build the image and start the container' }
        : st.up === 0
          ? { label: 'Start', icon: 'play' as const, action: 'app-start' as const, title: 'Start without building' }
          : { label: 'Stop', icon: 'stop' as const, action: 'app-stop' as const, title: 'Stop the container' }}
    <section>
      <div class="head">
        <span class="name-col">
          <span class="group-name" title={app.name}>{app.name}</span>
          <span class="badge blue kind-badge" title="Built from a Dockerfile by Berth">Dockerfile</span>
          <span class="muted small">{st.text}</span>
        </span>
        <span class="mono path" title={app.dockerfile}>{abbreviateHome(app.dockerfile)}</span>
        <div class="actions">
          <button
            class="btn primary-action"
            disabled={busy}
            title={busy ? 'A run of this app is going' : primary.title}
            onclick={() => projects.run(app, primary.action)}
          >
            <Icon name={primary.icon} size={14} />{primary.label}
          </button>
          <AppMenu name={app.name} {app} created={st.total > 0} running={st.up} onProjects />
        </div>
      </div>
    </section>
  {/each}
</main>

<style>
  main {
    display: flex;
    flex-direction: column;
    gap: 16px;
    padding: 0 20px 20px;
  }

  .lead {
    font-size: 12px;
  }

  .load-error {
    display: flex;
    align-items: center;
    gap: 12px;
  }

  .empty {
    line-height: 1.7;
  }

  h2.kind {
    margin: 6px 0 -6px;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-muted);
  }

  /* Every project header has the same height and layout: name and state,
     the path taking the room left, and the actions at the right edge. */
  .head {
    display: flex;
    align-items: center;
    gap: 12px;
    height: 36px;
    min-width: 0;
  }

  section:has(.t) .head {
    margin-bottom: 8px;
  }

  .name-col {
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: 10px;
    max-width: 45%;
    min-width: 0;
  }

  .group-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
    font-size: 14px;
  }

  .name-col .muted {
    flex: none;
  }

  .kind-badge {
    flex: none;
    padding: 0 6px;
    font-size: 11px;
  }

  /* Ends in an ellipsis; the tooltip has the whole path. */
  .path {
    flex: 1 1 0;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .actions {
    display: flex;
    flex: none;
    align-items: center;
    gap: 8px;
  }

  /* One width for every primary action, so they line up from row to row. */
  .primary-action {
    min-width: 116px;
    justify-content: center;
  }

  .small {
    font-size: 12px;
  }

  .scroll-x {
    overflow-x: auto;
  }

  .t {
    min-width: 720px;
  }

  .name-cell {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tag {
    flex: none;
    padding: 0 6px;
    font-size: 11px;
    font-weight: 400;
  }

  .services {
    color: var(--text-secondary);
    font-size: 12px;
  }

  .missing {
    color: var(--warn-text);
    font-size: 12px;
  }
</style>
