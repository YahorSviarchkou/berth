<!--
  The launchpad for everything Berth can start, also while nothing of it
  runs: compose projects with their scenarios, and Dockerfile apps. Open…
  (or a file dropped onto the window) adds the project of a compose file, or
  a Dockerfile. Projects that were never opened and have no scenarios are
  not listed: Up all for them is on Containers.
-->
<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { Project } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import type { AppView, Placement, Scenario } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
  import AppMenu from '../lib/components/AppMenu.svelte'
  import GroupHeader from '../lib/components/GroupHeader.svelte'
  import Icon from '../lib/components/Icon.svelte'
  import PortLinks from '../lib/components/PortLinks.svelte'
  import ProjectMenu from '../lib/components/ProjectMenu.svelte'
  import Spinner from '../lib/components/Spinner.svelte'
  import { countIssues, isRunning, publishedPorts, type IssueCounts } from '../lib/containers'
  import { docker } from '../lib/docker.svelte'
  import { collapsedFolders } from '../lib/collapsed.svelte'
  import { abbreviateHome, missingWhat, relativeTime } from '../lib/format'
  import { projects } from '../lib/projects.svelte'
  import { attempt } from '../lib/ui.svelte'
  import { projectRunning, scenarioCounts, scenarioRunning, scenarios, stopsOthers } from '../lib/scenarios.svelte'

  // A file edited by hand or a failed first load shows up when the screen
  // opens.
  $effect(() => {
    void scenarios.load()
    void projects.load()
  })

  // The files may come or go while the user is in another window.
  let looks = $state(0)
  function lookAgain() {
    looks++
    void projects.load()
  }

  const composeProjects = $derived(projects.listed)
  const loaded = $derived(scenarios.loaded && projects.loaded)
  const loadError = $derived(scenarios.error || projects.error)

  // What a run of a card or a scenario, which keeps its own files, would
  // miss; asked when the list changes and when the window gets the focus.
  let missing = $state.raw<Record<string, string>>({})
  const filesKey = (p: Project) => JSON.stringify([p.workingDir, p.configFiles ?? []])
  const missingOf = (p: Project) => missing[filesKey(p)] ?? ''
  $effect(() => {
    void looks
    const asked = new Map<string, Project>()
    for (const p of [...composeProjects, ...scenarios.items.map((s) => s.project)]) asked.set(filesKey(p), p)
    if (asked.size === 0) return
    let current = true
    App.MissingFiles([...asked.values()])
      .then((list) => {
        if (current) missing = Object.fromEntries([...asked.keys()].map((k, i) => [k, list?.[i] ?? '']))
      })
      .catch(() => {
        // Without an answer nothing is marked; a run says what is wrong.
      })
    return () => (current = false)
  })

  // With Docker down the screen still lists what Berth keeps; whatever needs
  // Docker waits for it.
  const offline = $derived(docker.connection !== 'connected')
  const offlineTitle = 'Docker is not connected'

  // "2 of 5 running", or "not created".
  function projectState(name: string): { text: string; up: number; total: number; issues?: IssueCounts } {
    if (offline) return { text: 'state unknown', up: 0, total: 0 }
    const cs = projects.containersOf(name)
    const up = cs.filter((c) => isRunning(c.state)).length
    if (cs.length === 0) return { text: 'not created', up, total: 0 }
    // As the group on Containers says it.
    return { text: `${up} of ${cs.length} running`, up, total: cs.length, issues: countIssues(cs) }
  }

  function appPorts(name: string) {
    return projects.containersOf(name).flatMap((c) => publishedPorts(c.ports))
  }

  function reload() {
    void scenarios.load()
    void projects.load()
  }

  // Stop all of a compose project that runs whole, by its containers.
  const stopping = new SvelteSet<string>()
  async function stopAll(name: string) {
    const ids = projects
      .containersOf(name)
      .filter((c) => isRunning(c.state))
      .map((c) => c.id)
    if (ids.length === 0) return
    stopping.add(name)
    await attempt(() => App.StopContainers(ids))
    stopping.delete(name)
  }

  // Restart of a scenario that runs whole, by its containers. They leave the
  // running state on the way, so the row keeps its button until the end.
  const restarting = new SvelteSet<string>()
  async function restart(sc: Scenario) {
    const ids = scenarioCounts(sc).running.map((c) => c.id)
    if (ids.length === 0) return
    restarting.add(sc.id)
    await attempt(() => App.RestartContainers(ids))
    restarting.delete(sc.id)
  }

  const upAllTitle = 'docker compose up -d: the services without a profile, and COMPOSE_PROFILES; stops nothing'

  // Group by: Type lists compose projects, then Dockerfile apps; Folder
  // puts both under the folder that holds their repository, then the
  // repository. Remembered across restarts.
  const groupByKey = 'berth.projectsGroupBy'
  let groupBy = $state<'type' | 'folder'>(readGroupBy())
  function readGroupBy(): 'type' | 'folder' {
    try {
      return localStorage.getItem(groupByKey) === 'folder' ? 'folder' : 'type'
    } catch {
      return 'type'
    }
  }
  function setGroupBy(v: 'type' | 'folder') {
    groupBy = v
    try {
      localStorage.setItem(groupByKey, v)
    } catch {
      // Unavailable storage: the choice holds until a restart.
    }
  }

  type Item = { key: string; name: string; dir: string } & (
    | { kind: 'compose'; project: Project }
    | { kind: 'app'; app: AppView }
  )

  function parentOf(path: string): string {
    const i = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'))
    return i > 0 ? path.slice(0, i) : ''
  }
  function baseOf(path: string): string {
    return path.slice(Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\')) + 1)
  }

  // A compose project's folder is its working dir, else its first file's;
  // an app's is its build context.
  const items = $derived<Item[]>([
    ...composeProjects.map((p): Item => ({
      kind: 'compose',
      key: `c:${p.name}`,
      name: p.name,
      dir: p.workingDir || parentOf(p.configFiles?.[0] ?? ''),
      project: p,
    })),
    ...projects.apps.map((a): Item => ({ kind: 'app', key: `a:${a.id}`, name: a.name, dir: a.context, app: a })),
  ])

  // Where Go placed each folder; asked for folders it has not placed yet,
  // when the folder view shows and when the list changes.
  let placements = $state<Record<string, Placement>>({})
  $effect(() => {
    if (groupBy !== 'folder') return
    const known = untrack(() => placements)
    // A folder still pending (a slow mount) is asked again with the next
    // change of the list.
    const missing = [...new Set(items.map((i) => i.dir))].filter((d) => d && (!(d in known) || known[d].pending))
    if (missing.length === 0) return
    App.ProjectFolders(missing)
      .then((list) => {
        const next = { ...placements }
        for (const p of list ?? []) next[p.dir] = p
        placements = next
      })
      .catch(() => {
        // Unplaced folders go to Other rather than vanish.
        const next = { ...placements }
        for (const d of missing) next[d] = { dir: d, repo: '', parent: '', inRepo: false, pending: false }
        placements = next
      })
  })

  // base is the folder the cards' paths are shown relative to.
  type RepoGroup = { key: string; label: string; title: string; inRepo: boolean; base: string; items: Item[] }
  type TopGroup = { key: string; label: string; title: string; repos: RepoGroup[]; items: Item[] }
  const otherKey = 'other'

  const tree = $derived.by((): TopGroup[] => {
    const tops = new Map<string, TopGroup>()
    const other: Item[] = []
    for (const it of items) {
      const pl = it.dir ? placements[it.dir] : undefined
      if (it.dir && !pl) continue
      if (!pl?.repo) {
        other.push(it)
        continue
      }
      // A folder right under home or the root has no parent level: it is
      // the top group, without a repository header.
      const topPath = pl.parent || pl.repo
      const topKey = pl.parent ? `p:${pl.parent}` : `r:${pl.repo}`
      let top = tops.get(topKey)
      if (!top) {
        top = { key: topKey, label: abbreviateHome(topPath), title: topPath, repos: [], items: [] }
        tops.set(topKey, top)
      }
      const repoKey = pl.parent ? `r:${pl.repo}` : `r-only:${pl.repo}`
      let repo = top.repos.find((r) => r.key === repoKey)
      if (!repo) {
        const label = pl.parent ? baseOf(pl.repo) : ''
        repo = { key: repoKey, label, title: pl.repo, inRepo: pl.inRepo, base: pl.repo, items: [] }
        top.repos.push(repo)
      }
      repo.items.push(it)
      top.items.push(it)
    }
    const byName = (a: { name: string }, b: { name: string }) => a.name.localeCompare(b.name)
    const out = [...tops.values()].sort((a, b) => a.title.localeCompare(b.title))
    for (const top of out) {
      top.repos.sort((a, b) => a.label.localeCompare(b.label))
      for (const r of top.repos) r.items.sort(byName)
    }
    if (other.length > 0) {
      other.sort(byName)
      out.push({
        key: otherKey,
        label: 'Other',
        title: 'Projects whose folder Berth does not know',
        repos: [{ key: 'r:other', label: '', title: '', inRepo: false, base: '', items: other }],
        items: other,
      })
    }
    return out
  })

  function setFolded(keys: string[], folded: boolean) {
    const present = tree.flatMap((t) => [t.key, ...t.repos.map((r) => r.key)])
    collapsedFolders.set(keys, folded, present)
  }

  // A project just opened comes into view, out of a collapsed folder too.
  $effect(() => {
    const name = projects.reveal
    if (!name || !loaded) return
    if (groupBy === 'folder') {
      const mine = (it: Item) => it.kind === 'compose' && it.name === name
      const top = tree.find((t) => t.items.some(mine))
      // Not placed yet: this runs again once it is.
      if (!top) return
      const keys = [top.key, ...top.repos.filter((r) => r.items.some(mine)).map((r) => r.key)]
      untrack(() => setFolded(keys, false))
    }
    void tick().then(() => {
      document.querySelector(`[data-project="${CSS.escape(name)}"]`)?.scrollIntoView({ block: 'nearest' })
      projects.reveal = null
    })
  })

  // "3 projects · 1 running"; how many run is unknown while Docker is down.
  function countText(list: Item[]): string {
    const n = `${list.length} ${list.length === 1 ? 'project' : 'projects'}`
    if (offline) return n
    const up = list.filter((it) => projectState(it.name).up > 0).length
    return `${n} · ${up} running`
  }
</script>

<svelte:window onfocus={lookAgain} />

<div class="toolbar">
  <span class="muted lead">Everything Berth can start, also while nothing of it runs.</span>
  <div class="grow"></div>
  <div class="group-by">
    <span id="projects-group-by" class="muted">Group by</span>
    <div class="segmented" role="group" aria-labelledby="projects-group-by">
      <button class:on={groupBy === 'type'} aria-pressed={groupBy === 'type'} onclick={() => setGroupBy('type')}>
        <Icon name="list" size={14} />Type
      </button>
      <button class:on={groupBy === 'folder'} aria-pressed={groupBy === 'folder'} onclick={() => setGroupBy('folder')}>
        <Icon name="folder" size={14} />Folder
      </button>
    </div>
  </div>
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
        <strong>Compose projects</strong> come from their compose file. Open one, or drop it onto the window, and Up all
        starts it.
      </p>
      <p>
        <strong>Scenarios</strong> bring up a chosen set of a compose project's services, for a project you opened or
        one that runs on Docker.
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

  {#snippet composeCard(p: Project, base = '')}
    {@const busy = scenarios.busy(p.name)}
    {@const items = scenarios.of(p.name)}
    {@const st = projectState(p.name)}
    <!-- As on Containers: a project that runs whole offers Stop all; Up all,
         which would only apply changes then, moves into the menu. -->
    {@const allUp = !offline && projectRunning(p.name)}
    {@const gone = missingOf(p)}
    <section data-project={p.name}>
      <GroupHeader name={p.name} state={st.text} issues={st.issues} files={p.configFiles ?? []} workingDir={p.workingDir} {base} missing={gone}>
        {#snippet actions()}
          {#if allUp}
            <button
              class="btn stop"
              disabled={busy || stopping.has(p.name)}
              title={busy ? 'A run of this project is going' : 'Stop every container of the project'}
              onclick={() => stopAll(p.name)}
            >
              {#if stopping.has(p.name)}<Spinner />{:else}<Icon name="stop" size={14} />{/if}Stop all
            </button>
          {:else}
            <button
              class="btn start"
              disabled={offline || busy || !!gone}
              title={gone || (offline ? offlineTitle : busy ? 'A run of this project is going' : upAllTitle)}
              onclick={() => scenarios.upAll(p)}
            >
              <Icon name="play" size={14} />Up all
            </button>
          {/if}
          <ProjectMenu project={p} created={st.total > 0} upAllInMenu={allUp} />
        {/snippet}
      </GroupHeader>

      {#if items.length === 0}
        <p class="no-scenarios">
          {#if gone}
            Its files are gone. If they do not come back, remove it from Projects in the ⋯ menu.
          {:else}
            No scenarios: Up all starts everything.
            <button class="link" disabled={offline} title={offline ? offlineTitle : undefined} onclick={() => scenarios.create(p)}>New scenario…</button>
          {/if}
        </p>
      {:else}
        <div class="box">
          {#each items as sc (sc.id)}
            {@const services = sc.services ?? []}
            {@const n = scenarioCounts(sc)}
            <!-- Every service runs: Up would only apply changes, so the row restarts them and Up moves into the
                 header's menu, unless it still has other services to stop. -->
            {@const whole = !offline && scenarioRunning(sc)}
            {@const lost = missingOf(sc.project)}
            {@const again = restarting.has(sc.id) || (whole && !stopsOthers(sc))}
            <div class="row">
              <div class="name-cell">
                <span class="name" title={sc.name}>{sc.name}</span>
                {#if sc.stopOthers}
                  <span class="badge grey tag" title="Up first stops the project's other services">stops others</span>
                {/if}
                {#if lost && lost !== gone}
                  <span class="badge amber tag" title={lost}>{missingWhat(lost)}</span>
                {/if}
              </div>
              <span class="mono services" title={services.join(', ')}>{services.join(', ')}</span>
              <span class="count">
                {#if offline}
                  <span class="muted">—</span>
                {:else if n.known + n.completed === 0}
                  <span class="muted" title="None of its services has a container yet">not created</span>
                {:else if n.known > 0}
                  <span class:muted={n.up === 0}>{n.up} of {n.known} running</span>
                {/if}
                {#if n.completed > 0}
                  <span class="muted" title="Did its work and ended with exit code 0; other services wait for that">{n.known > 0 ? '· ' : ''}{n.completed} done</span>
                {/if}
                {#if n.missing > 0 && n.known + n.completed > 0}
                  <span class="missing" title="No container yet, or no longer in the compose files">· {n.missing} missing</span>
                {/if}
              </span>
              <span class="row-actions" class:working={restarting.has(sc.id)}>
                {#if again}
                  <button
                    class="ib restart"
                    aria-label="Restart {sc.name}"
                    title={offline ? offlineTitle : "Restart the scenario's services"}
                    disabled={offline || busy || restarting.has(sc.id)}
                    onclick={() => restart(sc)}
                  >
                    {#if restarting.has(sc.id)}<Spinner />{:else}<Icon name="restart" />{/if}
                  </button>
                {:else}
                  <button
                    class="ib"
                    class:start={!whole}
                    aria-label="Up {sc.name}"
                    title={lost || (offline ? offlineTitle : sc.stopOthers ? 'Stop the others, then up' : 'Up')}
                    disabled={offline || busy || !!lost}
                    onclick={() => scenarios.up(sc)}
                  >
                    <Icon name="play" />
                  </button>
                {/if}
                <button
                  class="ib stop"
                  aria-label="Stop {sc.name}"
                  title={lost || (offline ? offlineTitle : n.running.length === 0 ? 'None of its services runs' : "Stop the scenario's services")}
                  disabled={offline || busy || restarting.has(sc.id) || n.running.length === 0 || !!lost}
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
      {/if}
    </section>
  {/snippet}

  {#snippet appCard(app: AppView, base = '')}
    {@const st = projectState(app.name)}
    {@const busy = scenarios.busy(app.name)}
    {@const ports = appPorts(app.name)}
    <!-- Built with Build only, or its container removed: the image waits to run. -->
    {@const builtOnly = !offline && st.total === 0 && !!app.builtAt}
    <!-- One primary action that follows the state, as on Containers; the rest is in the menu.
         A Dockerfile or build settings changed since the build are built again rather than run as they were. -->
    {@const primary = builtOnly && !app.stale
      ? { label: 'Run', icon: 'play' as const, tone: 'start', action: 'app-run' as const, title: 'Create and start the container from the built image, without building' }
      : st.total === 0
        ? { label: 'Build & Run', icon: 'build' as const, tone: '', action: 'app-up' as const, title: 'Build the image and start the container' }
        : st.up === 0
          ? { label: 'Start', icon: 'play' as const, tone: 'start', action: 'app-start' as const, title: 'Start without building' }
          : { label: 'Stop', icon: 'stop' as const, tone: 'stop', action: 'app-stop' as const, title: 'Stop the container' }}
    <!-- Start and Stop go through Docker alone; compose reads the files for the rest. -->
    {@const lost = primary.action === 'app-up' || primary.action === 'app-run' ? app.missing : ''}
    <section>
      <GroupHeader
        name={app.name}
        kind="dockerfile"
        state={builtOnly ? `Built ${relativeTime(new Date(app.builtAt))} · not running` : st.text}
        issues={st.issues}
        files={[app.dockerfile]}
        workingDir={app.context}
        {base}
        missing={app.missing}
      >
        {#snippet actions()}
          <button
            class="btn {primary.tone}"
            disabled={offline || busy || !!lost}
            title={lost || (offline ? offlineTitle : busy ? 'A run of this app is going' : primary.title)}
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
            <span class="stale">· The Dockerfile or build settings changed since the last build</span>
          {/if}
        </div>
      </div>
    </section>
  {/snippet}

  {#if groupBy === 'type'}
    {#if composeProjects.length > 0}
      <h2 class="kind">Compose projects · {composeProjects.length}</h2>
    {/if}
    {#each composeProjects as p (p.name)}
      {@render composeCard(p)}
    {/each}

    {#if projects.apps.length > 0}
      <h2 class="kind">Dockerfile apps · {projects.apps.length}</h2>
    {/if}
    {#each projects.apps as app (app.id)}
      {@render appCard(app)}
    {/each}
  {:else}
    {#each tree as top (top.key)}
      {@const topFolded = collapsedFolders.has(top.key)}
      <div class="folder top">
        <button class="folder-toggle" aria-expanded={!topFolded} onclick={() => setFolded([top.key], !topFolded)} title={top.title}>
          <span class="chevron"><Icon name="chevron" size={14} /></span>
          {#if top.key === otherKey}
            <span class="folder-name">{top.label}</span>
          {:else}
            <span class="mono folder-path"><span class="ltr">{top.label}</span></span>
          {/if}
        </button>
        <span class="muted small count-line">{countText(top.items)}</span>
      </div>
      {#if !topFolded}
        {#each top.repos as repo (repo.key)}
          {@const repoFolded = collapsedFolders.has(repo.key)}
          <div class="repo">
            {#if repo.label}
              <div class="folder">
                <button class="folder-toggle" aria-expanded={!repoFolded} onclick={() => setFolded([repo.key], !repoFolded)} title={repo.title}>
                  <span class="chevron"><Icon name="chevron" size={14} /></span>
                  <span class="folder-name">{repo.label}</span>
                </button>
                {#if !repo.inRepo}<span class="badge grey tag" title="No .git above it: grouped by its folder">folder</span>{/if}
                <span class="muted small count-line">{countText(repo.items)}</span>
              </div>
            {/if}
            {#if !repoFolded || !repo.label}
              <div class="items">
                {#each repo.items as it (it.key)}
                  {#if it.kind === 'compose'}
                    {@render composeCard(it.project, repo.base)}
                  {:else}
                    {@render appCard(it.app, repo.base)}
                  {/if}
                {/each}
              </div>
            {/if}
          </div>
        {/each}
      {/if}
    {/each}
  {/if}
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

  .no-scenarios {
    margin: 0;
    font-size: 12px;
    color: var(--text-muted);
  }

  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--link);
    font: inherit;
    cursor: pointer;
  }

  .link:hover:not(:disabled) {
    color: var(--link-hover);
    text-decoration: underline;
  }

  .link:disabled {
    color: inherit;
    cursor: default;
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
  .row:focus-within .row-actions,
  .row-actions.working {
    opacity: 1;
  }

  .working .ib.restart:disabled {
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

  .group-by {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
  }

  .folder {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .folder.top {
    margin-top: 4px;
    padding-bottom: 6px;
    border-bottom: 1px solid var(--border);
  }

  .folder-toggle {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
    margin-left: -4px;
    padding: 2px 6px 2px 2px;
    border: 0;
    border-radius: var(--radius-small);
    background: transparent;
    color: var(--text);
    font: 600 13px var(--font-sans);
    cursor: pointer;
  }

  .folder-toggle:hover {
    background: var(--bg-hover);
    color: var(--text-strong);
  }

  .chevron {
    display: inline-flex;
    flex: none;
    color: var(--text-muted);
    transition: transform 120ms ease;
  }

  .folder-toggle[aria-expanded='true'] .chevron {
    transform: rotate(90deg);
  }

  @media (prefers-reduced-motion: reduce) {
    .chevron {
      transition: none;
    }
  }

  /* Cut at the start, so the innermost folders stay in view. */
  .folder-path {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
    font-weight: 500;
    font-size: 12px;
  }

  .ltr {
    direction: ltr;
    unicode-bidi: isolate;
  }

  .folder-name {
    white-space: nowrap;
  }

  .count-line {
    flex: none;
    white-space: nowrap;
  }

  .small {
    font-size: 12px;
  }

  .repo {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding-left: 16px;
  }

  .items {
    display: flex;
    flex-direction: column;
    gap: 20px;
    padding-left: 18px;
    border-left: 1px solid var(--border);
  }
</style>
