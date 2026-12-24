<!--
  The "more" menu of a Dockerfile app, on its group on Containers and its
  header on Projects. Compose-file items (Up all, scenarios) do not apply:
  the app has no compose file, Berth writes its spec. Opening the menu
  checks whether the Dockerfile or the build settings changed since the last
  build, and whether the container runs an older image than the newest build;
  nothing watches the file or the image.
-->
<script lang="ts">
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import { docker } from '../docker.svelte'
  import type { App as AppModel } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/apps'
  import { projects } from '../projects.svelte'
  import { href, router } from '../router.svelte'
  import { scenarios } from '../scenarios.svelte'
  import Icon from './Icon.svelte'
  import Menu from './Menu.svelte'

  let {
    name,
    app,
    created,
    running,
    busy = false,
    onProjects = false,
    onrestart,
    onremove,
  }: {
    // The compose project the app runs as.
    name: string
    // Its run settings; undefined when Berth no longer has them.
    app: AppModel | undefined
    // It has a container.
    created: boolean
    running: number
    // An action on its containers is under way.
    busy?: boolean
    // On Projects, Remove also forgets the run settings, and the menu leads
    // to Containers instead of back to Projects.
    onProjects?: boolean
    onrestart?: () => void
    // Removes the project without its settings, for an unknown app.
    onremove?: () => void
  } = $props()

  const runBusy = $derived(scenarios.busy(name))
  const active = $derived(scenarios.activeRun(name))
  let stale = $state(false)
  // Build image made a new image the container does not run yet, or the
  // saved run settings differ from the container's.
  let outdated = $state(false)
  let settingsChanged = $state(false)
  // The build settings changed: only a build applies them, not a restart.
  let buildChanged = $state(false)

  function pick(disabled: boolean, close: () => void, fn: () => void) {
    if (disabled) return
    close()
    fn()
  }

  async function onopen() {
    stale = false
    outdated = false
    settingsChanged = false
    buildChanged = false
    if (!app || !created) return
    const id = app.id
    const [s, img] = await Promise.allSettled([App.AppStale(id), App.AppImage(id)])
    // A missing Dockerfile shows when the rebuild runs; an image that
    // cannot be read, when the run does.
    if (s.status === 'fulfilled') stale = s.value
    if (img.status === 'fulfilled') {
      outdated = img.value.outdated
      settingsChanged = img.value.settingsChanged
      buildChanged = img.value.buildChanged
    }
  }

  const missing = 'Berth has no run settings for this app any more'
</script>

<Menu
  label="More actions for {name}"
  busy={runBusy}
  busyTitle="A run of {name} is going"
  disabled={docker.connection === 'connected' ? '' : 'Docker is not connected'}
  {onopen}
>
  {#snippet children(close)}
    {#if active}
      <button class="menu-item" onclick={() => pick(false, close, () => scenarios.show(active.id))}>
        <span class="lead"><Icon name="file" size={13} /></span>Show the running output
      </button>
      <div class="menu-sep"></div>
    {/if}

    {#if onrestart}
      <button
        class="menu-item"
        aria-disabled={running === 0 || busy}
        title={running === 0 ? 'Nothing of this app runs' : busy ? 'An action is under way' : undefined}
        onclick={() => pick(running === 0 || busy, close, onrestart)}
      >
        <span class="lead"><Icon name="restart" size={13} /></span>Restart
      </button>
    {/if}
    {#if created && !buildChanged && (outdated || settingsChanged)}
      <button
        class="menu-item stale"
        aria-disabled={!app || runBusy}
        title={!app ? missing : runBusy ? 'A run of this app is going' : 'Recreate the container from the newest image and the saved settings, without building'}
        onclick={() => pick(!app || runBusy, close, () => app && projects.run(app, 'app-run'))}
      >
        <span class="lead"><Icon name="restart" size={13} /></span>
        <span class="text">
          {outdated ? 'Restart to use the new image' : 'Restart to apply the new settings'}
          <span class="hint">{outdated ? 'The container runs an older build' : 'The container runs with the previous run settings'}</span>
        </span>
      </button>
    {/if}
    {#if created}
      <button
        class="menu-item"
        class:stale
        aria-disabled={!app || runBusy}
        title={!app ? missing : runBusy ? 'A run of this app is going' : 'Build the image again and recreate the container'}
        onclick={() => pick(!app || runBusy, close, () => app && projects.run(app, 'app-rebuild'))}
      >
        <span class="lead"><Icon name="build" size={13} /></span>
        <span class="text">
          Rebuild & restart
          {#if stale}<span class="hint">The Dockerfile or build settings changed since the last build</span>{/if}
        </span>
      </button>
    {/if}
    <button
      class="menu-item"
      aria-disabled={!app || runBusy}
      title={!app
        ? missing
        : runBusy
          ? 'A run of this app is going'
          : created
            ? 'Build the image again; the container keeps running until you restart it'
            : 'Build the image without creating a container'}
      onclick={() => pick(!app || runBusy, close, () => app && projects.run(app, 'app-build'))}
    >
      <span class="lead"><Icon name="build" size={13} /></span>Build image
    </button>
    <button
      class="menu-item"
      aria-disabled={!app}
      title={app ? undefined : missing}
      onclick={() => pick(!app, close, () => app && projects.edit(app))}
    >
      <span class="lead"><Icon name="edit" size={13} /></span>Edit run settings…
    </button>
    {#if created}
      <button
        class="menu-item"
        onclick={() => pick(false, close, () => router.go(href.projectLogs(name, onProjects ? 'projects' : 'containers')))}
      >
        <span class="lead"><Icon name="list" size={13} /></span>Logs
      </button>
    {/if}
    {#if onProjects}
      {#if created}
        <button class="menu-item" onclick={() => pick(false, close, () => projects.showInContainers(name))}>
          <span class="lead"></span>Show in Containers
        </button>
      {/if}
    {:else}
      <button class="menu-item" onclick={() => pick(false, close, () => router.go(href.projects))}>
        <span class="lead"></span>Show on Projects
      </button>
    {/if}

    <div class="menu-sep"></div>
    <button
      class="menu-item danger"
      aria-disabled={busy || runBusy || (!app && !onremove)}
      title={busy || runBusy ? 'An action is under way' : undefined}
      onclick={() =>
        pick(busy || runBusy || (!app && !onremove), close, () => (app ? projects.askRemove(app, onProjects) : onremove?.()))}
    >
      <span class="lead"><Icon name="trash" size={13} /></span>Remove…
    </button>
  {/snippet}
</Menu>

<style>
  .lead {
    display: inline-flex;
    flex: none;
    width: 14px;
  }

  .text {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  /* Beats the menu's own item colour. */
  .menu-item.stale {
    color: var(--warn-text);
  }

  .hint {
    font-size: 11px;
    color: var(--text-muted);
  }
</style>
