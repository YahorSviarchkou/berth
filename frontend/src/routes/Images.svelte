<script lang="ts">
  import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
  import type { ImageView } from '../../bindings/github.com/YahorSviarchkou/berth'
  import FilterChips from '../lib/components/FilterChips.svelte'
  import Icon from '../lib/components/Icon.svelte'
  import SearchBox from '../lib/components/SearchBox.svelte'
  import Spinner from '../lib/components/Spinner.svelte'
  import VirtualRows from '../lib/components/VirtualRows.svelte'
  import { isRunning } from '../lib/containers'
  import { docker } from '../lib/docker.svelte'
  import { abbreviateHome, dirname, formatBytes, relativeTime, shortId } from '../lib/format'
  import { imageTags, isUntagged, registryLabel, removalItems } from '../lib/images'
  import { href } from '../lib/router.svelte'
  import { attempt, confirm } from '../lib/ui.svelte'

  type Filter = 'all' | 'used' | 'dangling'

  let filter: Filter = $state('all')
  let query = $state('')

  const images = docker.images

  $effect(() => {
    void images.load()
    // Removing a container frees its image, so container changes reload too.
    return docker.onChange((c) => {
      if (c.images || c.containers || c.resync) void images.load()
    })
  })

  const used = (i: ImageView) => (i.usedBy ?? []).length > 0

  const chips = $derived([
    { key: 'all' as const, label: 'All', count: images.items.length },
    { key: 'used' as const, label: 'In use', count: images.items.filter(used).length },
    { key: 'dangling' as const, label: 'Dangling', count: images.items.filter((i) => i.dangling).length },
  ])

  const rows = $derived.by(() => {
    const q = query.trim().toLowerCase()
    return images.items.filter((i) => {
      if (filter === 'used' && !used(i)) return false
      if (filter === 'dangling' && !i.dangling) return false
      if (!q) return true
      return i.repository.toLowerCase().includes(q) || imageTags(i).some((t) => t.toLowerCase().includes(q))
    })
  })

  // Docker refuses to remove an image a container still uses, so the bulk
  // action takes only the dangling images nothing uses.
  const removable = $derived(images.items.filter((i) => i.dangling && !used(i)))
  const removableSize = $derived(removable.reduce((sum, i) => sum + i.size, 0))

  // Go removes the image only while it still has the tags the dialog showed.
  function selection(img: ImageView) {
    return { id: img.id, tags: imageTags(img) }
  }

  async function removeDangling() {
    const list = removable
    if (list.length === 0) return
    const ok = await confirm.ask({
      title: `Remove ${list.length} dangling ${list.length === 1 ? 'image' : 'images'}?`,
      message: `These untagged images are deleted and free up to ${formatBytes(list.reduce((s, i) => s + i.size, 0))}.`,
      items: list.flatMap(removalItems),
      confirmLabel: 'Remove dangling',
    })
    if (ok) await attempt(() => App.RemoveImages(list.map(selection)))
  }

  async function removeImage(img: ImageView) {
    const tags = imageTags(img)
    const ok = await confirm.ask({
      title: 'Remove image?',
      message:
        `The image is deleted and frees up to ${formatBytes(img.size)}. It can be pulled or built again.` +
        (tags.length > 1 ? ` All ${tags.length} tags are removed.` : ''),
      items: removalItems(img),
      confirmLabel: 'Remove',
    })
    if (ok) await attempt(() => App.RemoveImages([selection(img)]))
  }

  function containerLink(name: string) {
    const c = docker.containerByName(name)
    return { href: c ? href.container(c.id) : undefined, state: c && !isRunning(c.state) ? c.state : '' }
  }
</script>

<div class="toolbar">
  <SearchBox bind:value={query} placeholder="Search by repository or tag" label="Search images" />
  <FilterChips options={chips} bind:value={filter} label="Filter images" />
  <div class="grow"></div>
  <button class="btn del" disabled={removable.length === 0} onclick={removeDangling}>
    <Icon name="trash" size={14} />Remove dangling · {formatBytes(removableSize)}
  </button>
</div>

<main>
  {#if images.error}
    <div class="load-error">Could not load images: {images.error}</div>
  {/if}

  <div class="scroll-x">
    <table class="t">
      <thead>
        <tr>
          <th scope="col" style:width="16%">Repository</th>
          <th scope="col" style:width="11%">Tag</th>
          <th scope="col" style:width="22%">Source</th>
          <th scope="col" style:width="12%">Image ID</th>
          <th scope="col" style:width="10%">Created</th>
          <th scope="col" style:width="8%">Size</th>
          <th scope="col" style:width="16%">Used by</th>
          <th scope="col" style:width="5%" class="right">Actions</th>
        </tr>
      </thead>
      <tbody>
        {#if !images.loaded && images.loading}
          <tr><td colspan="8" class="empty"><Spinner /> Loading images…</td></tr>
        {:else if images.loaded && rows.length === 0}
          <tr><td colspan="8" class="empty">{images.items.length === 0 ? 'No images.' : 'No images match the filter.'}</td></tr>
        {/if}
        <VirtualRows items={rows} key={(i) => `${i.id}|${i.repository}|${i.tag}`} rowHeight={61} colspan={8}>
          {#snippet row(img: ImageView)}
            {@const users = img.usedBy ?? []}
            {@const untagged = isUntagged(img)}
            {@const tags = imageTags(img)}
            <tr class="row">
              <th scope="row" class="ellipsis" class:dim={untagged} title={img.repository}>{untagged ? '<none>' : img.repository}</th>
              <td class="mono" class:dim={untagged} title={tags.length > 1 ? tags.join('\n') : img.tag}>
                <div class="tag">
                  <span class="ellipsis">{img.tag || '<none>'}</span>{#if tags.length > 1}<span class="more">+{tags.length - 1}</span>{/if}
                </div>
              </td>
              <td>
                <div class="source">
                  {#if img.source.kind === 'registry'}
                    <span class="badge blue src">{registryLabel(img.source.host)}</span>
                    <span class="mono sub ellipsis" title={img.source.registry}>{img.source.registry}</span>
                  {:else if img.source.kind === 'compose'}
                    <span class="badge green src">Built locally · compose</span>
                    {#if img.source.path}
                      {@render dockerfile(img.source.path)}
                    {:else}
                      <span class="sub">path unknown</span>
                    {/if}
                  {:else if img.source.kind === 'label'}
                    <span class="badge green src">Built locally</span>
                    <span class="mono sub ellipsis" title={img.source.path}>{img.source.path}</span>
                  {:else}
                    <span class="badge green src">Built locally</span>
                    {#if img.source.path}
                      {@render dockerfile(img.source.path)}
                    {:else}
                      <span class="sub ellipsis" title="Path unknown: built with plain docker build">path unknown · plain docker build</span>
                    {/if}
                  {/if}
                </div>
              </td>
              <td class="mono muted ellipsis">{shortId(img.id)}</td>
              <td class="muted">{relativeTime(img.created)}</td>
              <td class="mono">{formatBytes(img.size)}</td>
              <td title={users.join(', ')}>
                {#if users.length > 0}
                  <div class="users">
                    {#each users as name, i (name)}
                      {@const link = containerLink(name)}
                      {#if i > 0}{', '}{/if}{#if link.href}<a href={link.href}>{name}</a>{:else}{name}{/if}{#if link.state}
                        <span class="muted">&nbsp;({link.state})</span>{/if}
                    {/each}
                  </div>
                {:else if img.dangling}
                  <span class="badge amber">dangling</span>
                {:else}
                  <span class="muted">—</span>
                {/if}
              </td>
              <td class="right">
                <button
                  class="ib del"
                  aria-label="Remove image"
                  title={users.length > 0 ? `Used by ${users.join(', ')}. Remove the container first.` : 'Remove image'}
                  disabled={users.length > 0}
                  onclick={() => removeImage(img)}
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
  <div class="notes">
    <p>
      Source: an image with a registry digest was pulled from that registry. An image with none was built on this machine; its
      Dockerfile is known when it was built by compose or as a Dockerfile app, or carries an OCI source label.
    </p>
    <p>An image used by a container, even an exited one, can be removed only after that container is removed.</p>
  </div>
</main>

{#snippet dockerfile(path: string)}
  <span class="path-line">
    <span class="mono sub strong ellipsis" title={path}>{abbreviateHome(path)}</span>
    <button
      class="sib tiny"
      aria-label="Open build folder"
      title="Open build folder"
      onclick={() => attempt(() => App.OpenFolder(dirname(path)))}
    >
      <Icon name="folder" size={12} />
    </button>
  </span>
{/snippet}

<style>
  main {
    padding: 0 20px 20px;
  }

  .scroll-x {
    overflow-x: auto;
  }

  /* Fits the 920 px of the narrowest window without scrolling. */
  .t {
    min-width: 900px;
  }

  .tag {
    display: flex;
    min-width: 0;
  }

  .tag .ellipsis {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Two lines fit the row; the cell's tooltip lists them all. */
  .users {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
    overflow-wrap: anywhere;
  }

  .row {
    height: 61px;
  }

  .dim {
    color: var(--text-muted);
  }

  .source {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }

  .src {
    font-size: 11px;
    padding: 2px 7px;
    align-self: flex-start;
  }

  .more {
    flex: none;
    margin-left: 6px;
    font-family: var(--font-sans);
    font-size: 11px;
    color: var(--text-muted);
  }

  .sub {
    font-size: 11px;
    color: var(--text-muted);
  }

  .sub.strong {
    color: var(--text-secondary);
  }

  .path-line {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }

  .sib.tiny {
    width: 20px;
    height: 20px;
    border-radius: var(--radius-badge);
  }

  .notes {
    margin-top: 12px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .notes p {
    margin: 0;
  }
</style>
