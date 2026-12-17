<!--
  Confirms removing a compose project, as docker compose down does. Shows
  what ProjectResources found and returns exactly that, the volumes only
  when the user ticks them. For a Dockerfile app it also offers its image.
-->
<script lang="ts" module>
  export type RemoveProjectChoice = {
    containerIds: string[]
    networkIds: string[]
    volumeNames: string[]
    removeImage: boolean
  }
  // A Dockerfile app: its image when Docker has it ("" when not), the
  // containers outside the app that use it, and whether its run settings
  // go too.
  export type RemoveAppOptions = { image: string; imageUsers: string[]; forget: boolean }
</script>

<script lang="ts">
  import type { ProjectResources, ProjectVolume } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
  import { isStopped } from '../containers'
  import { docker } from '../docker.svelte'
  import { formatBytes } from '../format'

  let {
    res,
    app,
    onclose,
  }: { res: ProjectResources; app?: RemoveAppOptions; onclose: (choice: RemoveProjectChoice | null) => void } = $props()

  let dialog: HTMLDialogElement | undefined = $state()
  let withVolumes = $state(false)
  let withImage = $state(false)
  let closed = false

  const containers = $derived(res.containers ?? [])
  const networks = $derived(res.networks ?? [])
  const volumes = $derived(res.volumes ?? [])
  const running = $derived(containers.filter((c) => !isStopped(c.state)).length)
  // Volumes that other containers mount stay: removing them would fail.
  const removable = $derived(volumes.filter((v) => (v.usedByOthers ?? []).length === 0))

  $effect(() => {
    if (dialog && !dialog.open) dialog.showModal()
  })

  function plural(n: number, word: string): string {
    return `${n} ${word}${n === 1 ? '' : 's'}`
  }

  // "The container and the network are deleted", following what is listed.
  const deleted = $derived.by(() => {
    const parts: string[] = []
    if (containers.length > 0) parts.push(containers.length === 1 ? 'the container' : `the ${containers.length} containers`)
    if (networks.length > 0) parts.push(networks.length === 1 ? 'the network' : `the ${networks.length} networks`)
    if (parts.length === 0) return ''
    const text = `${parts.join(' and ')} ${containers.length + networks.length === 1 ? 'is' : 'are'} deleted, as docker compose down does.`
    return text[0].toUpperCase() + text.slice(1)
  })

  function volumeText(v: ProjectVolume): string {
    const name = v.anonymous ? v.name.slice(0, 12) : v.name
    const size = docker.volumeSizes.of(v.name)
    return size >= 0 ? `${name} · ${formatBytes(size)}` : name
  }

  function close(ok: boolean) {
    if (closed) return
    closed = true
    if (dialog?.open) dialog.close()
    onclose(
      ok
        ? {
            containerIds: containers.map((c) => c.id),
            networkIds: networks.map((n) => n.id),
            volumeNames: withVolumes ? removable.map((v) => v.name) : [],
            removeImage: !!app?.image && app.imageUsers.length === 0 && withImage,
          }
        : null,
    )
  }
</script>

<dialog class="confirm" bind:this={dialog} oncancel={() => close(false)} aria-labelledby="remove-project-title">
  <h2 id="remove-project-title">Remove {res.project}?</h2>
  {#if app}
    <p>
      {deleted}
      {app.forget ? 'Its run settings are deleted from Berth.' : 'Its run settings stay on the Projects screen.'}
      The Dockerfile stays.
    </p>
  {:else}
    <p>{deleted} Images are kept.</p>
  {/if}

  {#if containers.length > 0}
    <p class="head">
      {plural(containers.length, 'container')}{running > 0 ? ` (${running} running will be stopped)` : ''}
    </p>
    <ul class="mono">
      {#each containers as c (c.id)}
        <li>{c.name}</li>
      {/each}
    </ul>
  {/if}

  {#if networks.length > 0}
    <p class="head">{plural(networks.length, 'network')}</p>
    <ul class="mono">
      {#each networks as n (n.id)}
        <li>{n.name}</li>
      {/each}
    </ul>
  {/if}

  {#if app?.image && app.imageUsers.length > 0}
    <p class="kept-image">
      The image <span class="mono">{app.image}</span> stays: {app.imageUsers.join(', ')}
      {app.imageUsers.length === 1 ? 'uses' : 'use'} it.
    </p>
  {:else if app?.image}
    <label class="ack"><input type="checkbox" bind:checked={withImage} />Also delete the image <span class="mono">{app.image}</span></label>
  {/if}

  {#if volumes.length > 0}
    <label class="ack"><input type="checkbox" bind:checked={withVolumes} />Also delete volumes</label>
    {#if withVolumes}
      <ul class="mono">
        {#each volumes as v (v.name)}
          {@const users = v.usedByOthers ?? []}
          <li class:kept={users.length > 0} title={v.name}>
            {volumeText(v)}{#if users.length > 0}<span class="used">{` · used by ${users.join(', ')}`}</span>{/if}
          </li>
        {/each}
      </ul>
      {#if removable.length > 0}
        <p class="warning">Data in these volumes is deleted for good.</p>
      {/if}
    {/if}
  {/if}

  <div class="actions">
    <!-- svelte-ignore a11y_autofocus -->
    <button class="btn" autofocus onclick={() => close(false)}>Cancel</button>
    <button class="btn danger" onclick={() => close(true)}>
      {withVolumes && removable.length > 0 ? `Remove and delete ${plural(removable.length, 'volume')}` : 'Remove'}
    </button>
  </div>
</dialog>

<style>
  .head {
    margin-bottom: 6px;
    color: var(--text);
  }

  .kept {
    color: var(--text-muted);
  }

  .kept-image {
    color: var(--text-secondary);
  }

  .used {
    font-family: var(--font-sans);
  }
</style>
