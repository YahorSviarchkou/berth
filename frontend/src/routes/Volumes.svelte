<script lang="ts">
  import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { Volume } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
  import FilterChips from '../lib/components/FilterChips.svelte'
  import Icon from '../lib/components/Icon.svelte'
  import SearchBox from '../lib/components/SearchBox.svelte'
  import Spinner from '../lib/components/Spinner.svelte'
  import VirtualRows from '../lib/components/VirtualRows.svelte'
  import { isRunning } from '../lib/containers'
  import { docker } from '../lib/docker.svelte'
  import { formatBytes, relativeTime } from '../lib/format'
  import { href } from '../lib/router.svelte'
  import { attempt, confirm, copyText } from '../lib/ui.svelte'

  type Filter = 'all' | 'used' | 'unused'

  let filter: Filter = $state('all')
  let query = $state('')

  const volumes = docker.volumes
  const sizes = docker.volumeSizes

  // VolumeSizes() reads system df, which is slow: measure only while this
  // screen is open, and again only when Go says volumes changed. The rows
  // come from the fast Volumes() and show before the sizes.
  function load() {
    void volumes.load()
    void sizes.load()
  }

  $effect(() => {
    sizes.setOpen(true)
    load()
    const offChange = docker.onChange((c) => {
      if (c.volumes || c.resync) load()
    })
    return () => {
      offChange()
      sizes.setOpen(false)
    }
  })

  const used = (v: Volume) => (v.usedBy ?? []).length > 0
  const known = (n: number) => (n > 0 ? n : 0)

  const chips = $derived([
    { key: 'all' as const, label: 'All', count: volumes.items.length },
    { key: 'used' as const, label: 'In use', count: volumes.items.filter(used).length },
    { key: 'unused' as const, label: 'Unused', count: volumes.items.filter((v) => !used(v)).length },
  ])

  const rows = $derived.by(() => {
    const q = query.trim().toLowerCase()
    return volumes.items.filter((v) => {
      if (filter === 'used' && !used(v)) return false
      if (filter === 'unused' && used(v)) return false
      return !q || v.name.toLowerCase().includes(q)
    })
  })

  const unused = $derived(volumes.items.filter((v) => !used(v)))
  const unusedSize = $derived(unused.reduce((sum, v) => sum + known(sizes.of(v.name)), 0))
  const showUnusedSize = $derived(!sizes.pending && sizes.known && !volumes.loading)

  function displayName(v: Volume): string {
    return v.anonymous && v.name.length > 16 ? `${v.name.slice(0, 16)}…` : v.name
  }

  // Anonymous volumes are 64 hex characters; 12 tell them apart, as for IDs.
  function shortName(v: Volume): string {
    return v.anonymous ? v.name.slice(0, 12) : v.name
  }

  function removalItem(v: Volume): string {
    const size = sizes.pending || !sizes.known ? -1 : sizes.of(v.name)
    return size < 0 ? shortName(v) : `${shortName(v)} · ${formatBytes(size)}`
  }

  async function removeUnused() {
    const list = unused
    if (list.length === 0) return
    const ok = await confirm.ask({
      title: `Remove ${list.length} unused ${list.length === 1 ? 'volume' : 'volumes'}?`,
      items: list.map(removalItem),
      warning: 'The data in these volumes is deleted for good. It cannot be restored.',
      confirmLabel: 'Remove unused',
    })
    if (ok) await attempt(() => App.RemoveVolumes(list.map((v) => v.name)))
  }

  async function removeVolume(v: Volume) {
    const ok = await confirm.ask({
      title: 'Remove volume?',
      items: [v.name],
      warning: 'The data in this volume is deleted for good. It cannot be restored.',
      confirmLabel: 'Remove',
    })
    if (ok) await attempt(() => App.RemoveVolumes([v.name]))
  }

  function containerLink(name: string) {
    const c = docker.containerByName(name)
    return { href: c ? href.container(c.id) : undefined, state: c && !isRunning(c.state) ? c.state : '' }
  }
</script>

<div class="toolbar">
  <SearchBox bind:value={query} placeholder="Search by name" label="Search volumes" />
  <FilterChips options={chips} bind:value={filter} label="Filter volumes" />
  <div class="grow"></div>
  <button class="btn del" disabled={unused.length === 0 || volumes.loading} onclick={removeUnused}>
    <Icon name="trash" size={14} /><span>Remove unused <span class="size">{showUnusedSize ? `· ${formatBytes(unusedSize)}` : ''}</span></span>
  </button>
</div>

<main>
  {#if volumes.error}
    <div class="load-error">Could not load volumes: {volumes.error}</div>
  {/if}

  <div class="scroll-x">
    <table class="t">
      <thead>
        <tr>
          <th scope="col" style:width="22%">Name</th>
          <th scope="col" style:width="7%">Driver</th>
          <th scope="col" style:width="31%">Mountpoint</th>
          <th scope="col" style:width="8%">Size</th>
          <th scope="col" style:width="18%">Used by</th>
          <th scope="col" style:width="9%">Created</th>
          <th scope="col" style:width="5%" class="right">Actions</th>
        </tr>
      </thead>
      <tbody>
        {#if !volumes.loaded && volumes.loading}
          <tr><td colspan="7" class="empty"><Spinner /> Loading volumes…</td></tr>
        {:else if volumes.loaded && rows.length === 0}
          <tr><td colspan="7" class="empty">{volumes.items.length === 0 ? 'No volumes.' : 'No volumes match the filter.'}</td></tr>
        {/if}
        <VirtualRows items={rows} key={(v) => v.name} rowHeight={53} colspan={7}>
          {#snippet row(v: Volume)}
            {@const users = v.usedBy ?? []}
            {@const size = sizes.of(v.name)}
            <tr class="row">
              <th scope="row" class="mono ellipsis" title={v.name}>
                {displayName(v)}{#if v.anonymous}<span class="anon">&nbsp;anonymous</span>{/if}
              </th>
              <td class="mono muted ellipsis">{v.driver}</td>
              <td>
                <span class="mountpoint">
                  <span class="mono muted ellipsis small" title={v.mountpoint}>{v.mountpoint}</span>
                  {#if v.mountpoint}
                    <button class="sib" aria-label="Copy mountpoint" title="Copy mountpoint" onclick={() => copyText(v.mountpoint)}>
                      <Icon name="copy" size={13} />
                    </button>
                  {/if}
                </span>
              </td>
              <td class="mono">
                {#if sizes.pending}<Spinner label="Measuring size" />{:else if size < 0}<span class="muted">—</span>{:else}{formatBytes(size)}{/if}
              </td>
              <td class="ellipsis" title={users.join(', ')}>
                {#if users.length > 0}
                  {#each users as name, i (name)}
                    {@const link = containerLink(name)}
                    {#if i > 0}{', '}{/if}{#if link.href}<a href={link.href}>{name}</a>{:else}{name}{/if}{#if link.state}
                      <span class="muted">&nbsp;({link.state})</span>{/if}
                  {/each}
                {:else}
                  <span class="badge amber">unused</span>
                {/if}
              </td>
              <td class="muted ellipsis">{relativeTime(v.created)}</td>
              <td class="right">
                <button
                  class="ib del"
                  aria-label="Remove volume"
                  title={users.length > 0 ? `Used by ${users.join(', ')}. Remove the container first.` : 'Remove volume'}
                  disabled={users.length > 0}
                  onclick={() => removeVolume(v)}
                >
                  <Icon name="trash" />
                </button>
              </td>
            </tr>
          {/snippet}
        </VirtualRows>
      </tbody>
    </table>
  </div>
  <p class="note">
    Mountpoints are under /var/lib/docker/volumes, which only root can read, so Berth shows them as text to copy. Removing a volume
    deletes its data for good.
  </p>
</main>

<style>
  main {
    padding: 0 20px 20px;
  }

  .scroll-x {
    overflow-x: auto;
  }

  .t {
    min-width: 860px;
  }

  .row {
    height: 53px;
  }

  .anon {
    font-family: var(--font-sans);
    font-size: 12px;
    font-weight: 400;
    color: var(--text-muted);
  }

  .mountpoint {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }

  .small {
    font-size: 12px;
  }

  /* Room for the size, so the button does not grow when system df answers. */
  .size {
    display: inline-block;
    min-width: 8ch;
    text-align: left;
  }
</style>
