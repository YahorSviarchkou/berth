<!--
  The launchpad for everything Berth can start, also while nothing of it
  runs: compose projects with their scenarios, and Dockerfile apps. Open…
  (or a file dropped onto the window) adds a compose file, then offers a
  new scenario for it, or a Dockerfile. Projects without scenarios are not
  listed: Up all for them is on Containers.
-->
<script lang="ts">
  import type { Scenario } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
  import AppMenu from '../lib/components/AppMenu.svelte'
  import GroupHeader from '../lib/components/GroupHeader.svelte'
  import Icon from '../lib/components/Icon.svelte'
  import PortLinks from '../lib/components/PortLinks.svelte'
  import ProjectMenu from '../lib/components/ProjectMenu.svelte'
  import Spinner from '../lib/components/Spinner.svelte'
  import { isRunning, publishedPorts } from '../lib/containers'
  import { docker } from '../lib/docker.svelte'
  import { relativeTime } from '../lib/format'
  import { projects } from '../lib/projects.svelte'
  import { scenarios, serviceStates } from '../lib/scenarios.svelte'

  // A file edited by hand or a failed first load shows up when the screen
  // opens.
  $effect(() => {
    void scenarios.load()
    void projects.load()
  })

  const composeProjects = $derived(projects.listed)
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

  // With Docker down the screen still lists what Berth keeps; whatever needs
  // Docker waits for it.
  const offline = $derived(docker.connection !== 'connected')
  const offlineTitle = 'Docker is not connected'

  // "2 of 5 running", or "not created".
  function projectState(name: string): { text: string; up: number; total: number } {
    if (offline) return { text: 'state unknown', up: 0, total: 0 }
    const cs = projects.containersOf(name)
    const up = cs.filter((c) => isRunning(c.state)).length
    if (cs.length === 0) return { text: 'not created', up, total: 0 }
    // As the group on Containers says it.
    return { text: `${up} of ${cs.length} running`, up, total: cs.length }
  }

  function appPorts(name: string) {
    return projects.containersOf(name).flatMap((c) => publishedPorts(c.ports))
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
  <button
    class="btn"
    disabled={offline || projects.opening}
    title={offline ? offlineTitle : 'Open a compose file or a Dockerfile'}
    onclick={() => projects.open()}
  >
    {#if projects.opening}<Spinner />{:else}<Icon name="file" size={14} />{/if}Open…
  </button>
  <button class="btn" disabled={offline} title={offline ? offlineTitle : undefined} onclick={() => scenarios.create(null)}>
    <Icon name="plus" size={14} />New scenario…
  </button>
</div>

<main>
  {#if offline}
    <div class="offline">
      <span>Docker is not connected{docker.downError ? `: ${docker.downError}` : ''}. Runs and Open… wait for it.</span>
      <button class="btn small" onclick={() => docker.connect()}>Retry</button>
    </div>
  {/if}

  {#if loadError}
    <div class="load-error">
      <span>Could not load projects: {loadError}</span>
      <button class="btn small" onclick={reload}>Retry</button>
    </div>
  {/if}

  {#if loaded && !loadError && composeProjects.length === 0 && projects.apps.length === 0}
    <div class="empty">
      <p>
        <strong>Scenarios</strong> bring up a chosen set of a compose project's services, for a project that runs on
        Docker or one you open from its compose file.
      </p>
      <p>
        <strong>Dockerfile apps</strong> build and run a Dockerfile as a one-service compose project. Open one, or drop
        it onto the window.
      </p>
      <div class="empty-actions">
        <button class="btn" disabled={offline} title={offline ? offlineTitle : undefined} onclick={() => scenarios.create(null)}>
          <Icon name="plus" size={14} />New scenario…
        </button>
        <button class="btn" disabled={offline || projects.opening} title={offline ? offlineTitle : undefined} onclick={() => projects.open()}>
          {#if projects.opening}<Spinner />{:else}<Icon name="file" size={14} />{/if}Open…
        </button>
      </div>
    </div>
  {/if}

  {#if composeProjects.length > 0}
    <h2 class="kind">Compose projects · {composeProjects.length}</h2>
  {/if}
  {#each composeProjects as p (p.name)}
    {@const busy = scenarios.busy(p.name)}
    {@const items = scenarios.of(p.name)}
    {@const st = projectState(p.name)}
    <section>
      <GroupHeader name={p.name} state={st.text} files={p.configFiles ?? []} workingDir={p.workingDir}>
        {#snippet actions()}
          <button
            class="btn"
            disabled={offline || busy}
            title={offline ? offlineTitle : busy ? 'A run of this project is going' : upAllTitle}
            onclick={() => scenarios.upAll(p)}
          >
            <Icon name="play" size={14} />Up all
          </button>
          <ProjectMenu project={p} created={st.total > 0} />
        {/snippet}
      </GroupHeader>

      <div class="box">
        {#each items as sc (sc.id)}
          {@const services = sc.services ?? []}
          {@const n = counts(sc)}
          <div class="row">
            <div class="name-cell">
              <span class="name" title={sc.name}>{sc.name}</span>
              {#if sc.stopOthers}
                <span class="badge grey tag" title="Up first stops the project's other services">stops others</span>
              {/if}
            </div>
            <span class="mono services" title={services.join(', ')}>{services.join(', ')}</span>
            <span class="count">
              {#if offline}
                <span class="muted">—</span>
              {:else if n.known === 0}
                <span class="muted" title="None of its services has a container yet">not created</span>
              {:else}
                <span class:muted={n.up === 0}>{n.up} of {n.known} running</span>
              {/if}
              {#if n.missing > 0 && n.known > 0}
                <span class="missing" title="No container yet, or no longer in the compose files">· {n.missing} missing</span>
              {/if}
            </span>
            <span class="row-actions">
              <button
                class="ib start"
                aria-label="Up {sc.name}"
                title={offline ? offlineTitle : sc.stopOthers ? 'Stop the others, then up' : 'Up'}
                disabled={offline || busy}
                onclick={() => scenarios.up(sc)}
              >
                <Icon name="play" />
              </button>
              <button
                class="ib"
                aria-label="Stop {sc.name}"
                title={offline ? offlineTitle : n.up === 0 ? 'None of its services runs' : "Stop the scenario's services"}
                disabled={offline || busy || n.up === 0}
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
            </span>
          </div>
        {/each}
      </div>
    </section>
  {/each}

  {#if projects.apps.length > 0}
    <h2 class="kind">Dockerfile apps · {projects.apps.length}</h2>
  {/if}
  {#each projects.apps as app (app.id)}
    {@const st = projectState(app.name)}
    {@const busy = scenarios.busy(app.name)}
    {@const ports = appPorts(app.name)}
    <!-- Built with Build only, or its container removed: the image waits to run. -->
    {@const builtOnly = !offline && st.total === 0 && !!app.builtAt}
    <!-- One primary action that follows the state, as on Containers; the rest is in the menu.
         A Dockerfile changed since the build is built again rather than run as it was. -->
    {@const primary = builtOnly && !app.stale
      ? { label: 'Run', icon: 'play' as const, action: 'app-run' as const, title: 'Create and start the container from the built image, without building' }
      : st.total === 0
        ? { label: 'Build & Run', icon: 'build' as const, action: 'app-up' as const, title: 'Build the image and start the container' }
        : st.up === 0
          ? { label: 'Start', icon: 'play' as const, action: 'app-start' as const, title: 'Start without building' }
          : { label: 'Stop', icon: 'stop' as const, action: 'app-stop' as const, title: 'Stop the container' }}
    <section>
      <GroupHeader
        name={app.name}
        kind="dockerfile"
        state={builtOnly ? `Built ${relativeTime(new Date(app.builtAt))} · not running` : st.text}
        files={[app.dockerfile]}
        workingDir={app.context}
      >
        {#snippet actions()}
          <button
            class="btn"
            disabled={offline || busy}
            title={offline ? offlineTitle : busy ? 'A run of this app is going' : primary.title}
            onclick={() => (primary.action === 'app-run' ? projects.runImage(app) : projects.run(app, primary.action))}
          >
            <Icon name={primary.icon} size={14} />{primary.label}
          </button>
          <AppMenu name={app.name} {app} created={st.total > 0} running={st.up} onProjects />
        {/snippet}
      </GroupHeader>

      <div class="box">
        <div class="line">
          <span class="mono" title="The image Berth builds">{app.image}</span>
          {#if ports.length > 0}
            <span class="sep">·</span><span class="mono"><PortLinks {ports} /></span>
          {/if}
          {#if !builtOnly}
            <span class="sep">·</span>
            {#if app.builtAt}
              <span class="muted">Built {relativeTime(new Date(app.builtAt))}</span>
            {:else}
              <span class="muted">Not built yet</span>
            {/if}
          {/if}
          {#if app.stale}
            <span class="stale">· The Dockerfile changed since the last build</span>
          {/if}
        </div>
      </div>
    </section>
  {/each}
</main>

<style>
  main {
    display: flex;
    flex-direction: column;
    gap: 20px;
    padding: 0 20px 20px;
  }

  .lead {
    font-size: 12px;
  }

  .offline {
    display: flex;
    align-items: center;
    gap: 12px;
    color: var(--warn-text);
    font-size: 12px;
  }

  .load-error {
    display: flex;
    align-items: center;
    gap: 12px;
  }

  .empty {
    max-width: 560px;
    margin: 40px auto 0;
    line-height: 1.6;
    color: var(--text-secondary);
  }

  .empty p {
    margin: 0 0 10px;
  }

  .empty strong {
    color: var(--text);
    font-weight: 600;
  }

  .empty-actions {
    display: flex;
    justify-content: center;
    gap: 8px;
    margin-top: 16px;
  }

  h2.kind {
    margin: 4px 0 -8px;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-muted);
  }

  /* The bordered box Containers draws around its table. */
  .box {
    border: 1px solid var(--border-table);
    border-radius: var(--radius-card);
    overflow: clip;
    font-size: 13px;
  }

  .row {
    display: grid;
    grid-template-columns: minmax(0, 24%) minmax(0, 1fr) minmax(0, 150px) auto;
    align-items: center;
    gap: 12px;
    box-sizing: border-box;
    min-height: 44px;
    padding: 4px 8px 4px 12px;
    border-bottom: 1px solid var(--border-row);
  }

  .row:last-child {
    border-bottom: 0;
  }

  .row:hover {
    background: var(--bg-row-hover);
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
    font-weight: 500;
  }

  .tag {
    flex: none;
    padding: 0 6px;
    font-size: 11px;
    font-weight: 400;
  }

  .services {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-muted);
    font-size: 12px;
  }

  .count {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .missing {
    color: var(--warn-text);
    font-size: 12px;
  }

  /* Always there, so the keyboard and a narrow window reach them; quieter
     until the row is hovered or focused. */
  .row-actions {
    display: flex;
    white-space: nowrap;
    opacity: 0.6;
  }

  .row:hover .row-actions,
  .row:focus-within .row-actions {
    opacity: 1;
  }

  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    box-sizing: border-box;
    min-height: 44px;
    padding: 8px 12px;
  }

  .sep {
    color: var(--text-muted);
  }

  .stale {
    color: var(--warn-text);
  }
</style>
