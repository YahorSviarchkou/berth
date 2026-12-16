<script lang="ts">
  import type { Scenario } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
  import Icon from '../lib/components/Icon.svelte'
  import Spinner from '../lib/components/Spinner.svelte'
  import { abbreviateHome } from '../lib/format'
  import { runningCount, scenarios } from '../lib/scenarios.svelte'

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
</script>

<div class="toolbar">
  <span class="muted lead">Saved sets of services of one compose project, brought up with one click, even when the project is down.</span>
  <div class="grow"></div>
  <button class="btn" onclick={() => scenarios.create(null)}><Icon name="plus" size={14} />New scenario…</button>
</div>

<main>
  {#if scenarios.error}
    <div class="load-error">Could not load scenarios: {scenarios.error}</div>
  {/if}

  {#if scenarios.loaded && !scenarios.error && groups.length === 0}
    <div class="empty">
      No scenarios yet. Create one here or from a compose project on the Containers screen.
    </div>
  {/if}

  {#each groups as g (g.project.name)}
    {@const busy = scenarios.busy(g.project.name)}
    <section>
      <div class="group-head">
        <span class="group-name">{g.project.name}</span>
        {#if g.project.workingDir}
          <span class="mono path" title={g.project.workingDir}>{abbreviateHome(g.project.workingDir)}</span>
        {/if}
        {#if busy}<span class="muted small running"><Spinner />Running a scenario…</span>{/if}
        <div class="grow"></div>
        <button class="btn small" onclick={() => scenarios.create(g.project)}><Icon name="plus" size={14} />New scenario…</button>
      </div>

      <div class="scroll-x">
        <table class="t">
          <thead>
            <tr>
              <th scope="col" style:width="22%">Name</th>
              <th scope="col" style:width="44%">Services</th>
              <th scope="col" style:width="14%">Running</th>
              <th scope="col" style:width="20%" class="right">Actions</th>
            </tr>
          </thead>
          <tbody>
            {#each g.items as sc (sc.id)}
              {@const services = sc.services ?? []}
              {@const up = runningCount(sc)}
              <tr>
                <th scope="row" class="ellipsis" title={sc.name}>
                  {sc.name}
                  {#if sc.stopOthers}<span class="badge grey" title="Up stops the project's other services">exclusive</span>{/if}
                </th>
                <td class="mono ellipsis services" title={services.join(', ')}>{services.join(', ')}</td>
                <td class:muted={up === 0}>{up} of {services.length}</td>
                <td class="right">
                  <button class="ib start" aria-label="Up" title="Up" disabled={busy} onclick={() => scenarios.up(sc)}>
                    <Icon name="play" />
                  </button>
                  <button class="ib" aria-label="Stop" title="Stop the scenario's services" disabled={busy || up === 0} onclick={() => scenarios.stop(sc)}>
                    <Icon name="stop" />
                  </button>
                  <button class="ib" aria-label="Edit" title="Edit" onclick={() => scenarios.edit(sc)}>
                    <Icon name="edit" />
                  </button>
                  <button class="ib del" aria-label="Delete" title="Delete" onclick={() => scenarios.remove(sc)}>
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

  .group-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    margin-bottom: 8px;
  }

  .group-name {
    font-weight: 600;
    font-size: 14px;
  }

  .grow {
    flex: 1;
  }

  .path {
    font-size: 12px;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }

  .small {
    font-size: 12px;
  }

  .running {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .scroll-x {
    overflow-x: auto;
  }

  .t {
    min-width: 720px;
  }

  .services {
    color: var(--text-secondary);
    font-size: 12px;
  }

  th .badge {
    margin-left: 6px;
    padding: 0 6px;
    font-size: 11px;
    font-weight: 400;
  }
</style>
