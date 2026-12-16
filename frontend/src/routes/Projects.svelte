<script lang="ts">
  import type { Scenario } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
  import Icon from '../lib/components/Icon.svelte'
  import Spinner from '../lib/components/Spinner.svelte'
  import { isRunning } from '../lib/containers'
  import { abbreviateHome } from '../lib/format'
  import { scenarios, serviceStates } from '../lib/scenarios.svelte'

  // A file edited by hand or a failed first load shows up when the screen
  // opens.
  $effect(() => {
    void scenarios.load()
  })

  // Scenarios by project, in the order Go lists them.
  const groups = $derived.by(() => {
    const out: { project: Scenario['project']; items: Scenario[] }[] = []
    for (const sc of scenarios.items) {
      const last = out[out.length - 1]
      if (last && last.project.name === sc.project.name) last.items.push(sc)
      else out.push({ project: sc.project, items: [sc] })
    }
    return out
  })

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
</script>

<div class="toolbar">
  <span class="muted lead">Saved sets of services of one compose project, brought up with one click, even when the project is down.</span>
  <div class="grow"></div>
  <button class="btn" onclick={() => scenarios.create(null)}><Icon name="plus" size={14} />New scenario…</button>
</div>

<main>
  {#if scenarios.error}
    <div class="load-error">
      <span>Could not load scenarios: {scenarios.error}</span>
      <button class="btn small" onclick={() => scenarios.load()}>Retry</button>
    </div>
  {/if}

  {#if scenarios.loaded && !scenarios.error && groups.length === 0}
    <div class="empty">
      No scenarios yet. Create one here or from a compose project's menu on the Containers screen.<br />
      Scenarios of a project that is fully down stay here, ready to bring it up.
    </div>
  {/if}

  {#each groups as g (g.project.name)}
    {@const busy = scenarios.busy(g.project.name)}
    {@const active = scenarios.activeRun(g.project.name)}
    <section>
      <div class="group-head">
        <span class="group-name">{g.project.name}</span>
        {#if g.project.workingDir}
          <span class="mono path" title={g.project.workingDir}>{abbreviateHome(g.project.workingDir)}</span>
        {/if}
        <div class="grow"></div>
        <!-- The slot keeps its width, so the header does not shift when a run starts. -->
        <button
          class="btn small"
          disabled={busy}
          title={busy ? 'A run of this project is going' : 'docker compose up -d: the services without a profile, and COMPOSE_PROFILES; stops nothing'}
          onclick={() => scenarios.upAll(g.project)}
        >
          <Icon name="play" size={14} />Up all
        </button>
        <div class="slot">
          {#if active}
            <button class="btn small" title="Show the output of the running scenario" onclick={() => scenarios.show(active.id)}>
              <Spinner />Running · Show output
            </button>
          {:else if busy}
            <span class="muted small starting"><Spinner />Starting…</span>
          {/if}
        </div>
      </div>

      <div class="scroll-x">
        <table class="t">
          <thead>
            <tr>
              <th scope="col" style:width="26%">Name</th>
              <th scope="col" style:width="38%">Services</th>
              <th scope="col" style:width="16%">Running</th>
              <th scope="col" style:width="20%" class="right">Actions</th>
            </tr>
          </thead>
          <tbody>
            {#each g.items as sc (sc.id)}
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

  .load-error {
    display: flex;
    align-items: center;
    gap: 12px;
  }

  .empty {
    line-height: 1.7;
  }

  .group-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    min-height: 28px;
    margin-bottom: 8px;
  }

  .group-name {
    font-weight: 600;
    font-size: 14px;
  }

  .grow {
    flex: 1;
  }

  .slot {
    display: flex;
    justify-content: flex-end;
    min-width: 180px;
  }

  .slot .btn {
    gap: 8px;
  }

  .starting {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .path {
    font-size: 12px;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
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
