<script lang="ts">
  import { untrack } from 'svelte'
  import ConfirmDialog from './lib/components/ConfirmDialog.svelte'
  import DependencyGraph from './lib/components/DependencyGraph.svelte'
  import ErrorScreen from './lib/components/ErrorScreen.svelte'
  import NotificationBell from './lib/components/NotificationBell.svelte'
  import RemoveProjectDialog from './lib/components/RemoveProjectDialog.svelte'
  import RunForm from './lib/components/RunForm.svelte'
  import RunPanel from './lib/components/RunPanel.svelte'
  import ScenarioEditor from './lib/components/ScenarioEditor.svelte'
  import Toasts from './lib/components/Toasts.svelte'
  import UpdateChip from './lib/components/UpdateChip.svelte'
  import UpdateToast from './lib/components/UpdateToast.svelte'
  import VersionPopover from './lib/components/VersionPopover.svelte'
  import Winter from './lib/components/Winter.svelte'
  import { App as Backend } from '../bindings/github.com/YahorSviarchkou/berth'
  import { dependencyGraph } from './lib/depgraph.svelte'
  import { docker } from './lib/docker.svelte'
  import { formatBytes } from './lib/format'
  import { notices } from './lib/notices.svelte'
  import { href, router } from './lib/router.svelte'
  import Spinner from './lib/components/Spinner.svelte'
  import { projects } from './lib/projects.svelte'
  import { panelSize } from './lib/runpanel.svelte'
  import { runTitle, scenarios } from './lib/scenarios.svelte'
  import { layout } from './lib/ui.svelte'
  import { update } from './lib/update.svelte'
  import { cpuText, totalUsage } from './lib/usage'
  import ContainerDetails from './routes/ContainerDetails.svelte'
  import Containers from './routes/Containers.svelte'
  import Images from './routes/Images.svelte'
  import ProjectLogs from './routes/ProjectLogs.svelte'
  import Projects from './routes/Projects.svelte'
  import Volumes from './routes/Volumes.svelte'

  docker.start()
  update.start()
  scenarios.start()
  projects.start()
  notices.start()

  let version = $state('')
  Backend.Version().then((v) => (version = v))

  const route = $derived(router.route)
  const section = $derived(
    route.name === 'container' ? 'containers' : route.name === 'projectLogs' ? route.from : route.name,
  )

  // A run the panel does not show: the footer leads back to it.
  const hiddenRun = $derived(scenarios.hiddenRun)

  // The run panel takes the whole room of the screen.
  const covered = $derived(
    !!scenarios.shown && !scenarios.panelCollapsed && panelSize.fills && !layout.logsFullScreen,
  )

  function uncover() {
    if (covered) panelSize.restore()
  }

  // Going to a screen brings it into view. The links in the navigation call
  // uncover too: the one of the current screen changes no route.
  $effect(() => {
    void route
    untrack(uncover)
  })

  const containerUsage = $derived(totalUsage(Object.values(docker.listStats)))

  const imageTotals = $derived.by(() => {
    const items = docker.images.items
    const size = items.reduce((sum, i) => sum + i.size, 0)
    const reclaimable = items
      .filter((i) => i.dangling && (i.usedBy ?? []).length === 0)
      .reduce((sum, i) => sum + i.size, 0)
    return { count: items.length, size, reclaimable }
  })

  const buildCache = $derived(docker.buildCache.value)

  const volumeTotals = $derived.by(() => {
    const items = docker.volumes.items
    const sizes = docker.volumeSizes
    const known = (n: number) => (n > 0 ? n : 0)
    const size = items.reduce((sum, v) => sum + known(sizes.of(v.name)), 0)
    const reclaimable = items
      .filter((v) => (v.usedBy ?? []).length === 0)
      .reduce((sum, v) => sum + known(sizes.of(v.name)), 0)
    // Counts show at once; sizes only once system df has answered.
    const sized = !sizes.pending && sizes.known
    return { count: items.length, size, reclaimable, sized }
  })

  function plural(n: number, word: string): string {
    return `${n} ${word}${n === 1 ? '' : 's'}`
  }
</script>

<!-- A compose file or a Dockerfile dropped anywhere opens as Open… does; Wails marks the target while a file is over it. -->
<div class="shell" data-file-drop-target>
  {#if !layout.logsFullScreen}
    <header>
      <Winter />
      <div class="brand">
        <!-- The anchor of build/appicon.png on a 24 grid. -->
        <svg
          width="22"
          height="22"
          viewBox="0 0 24 24"
          fill="none"
          stroke="var(--accent)"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <circle cx="12" cy="5" r="3" />
          <path d="M12 8v14M8.5 11h7M5 12H2a10 10 0 0 0 20 0h-3" />
        </svg>
        <span>Berth</span>
      </div>
      <nav>
        <a href={href.containers} class:active={section === 'containers'} onclick={uncover}>Containers</a>
        <a href={href.images} class:active={section === 'images'} onclick={uncover}>Images</a>
        <a href={href.volumes} class:active={section === 'volumes'} onclick={uncover}>Volumes</a>
        <a href={href.projects} class:active={section === 'projects'} onclick={uncover}>Projects</a>
      </nav>
      <NotificationBell />
    </header>
  {/if}

  <div class="main" bind:clientHeight={panelSize.room}>
    <div class="content" data-scroller inert={covered}>
      {#if docker.connection === 'down' && route.name === 'projects'}
        <!-- Scenarios and apps live in Berth's own store: the screen lists them and says what waits for Docker. -->
        <Projects />
      {:else if docker.connection === 'down'}
        <ErrorScreen error={docker.downError} onretry={() => docker.connect()} />
      {:else if docker.connection === 'connected'}
        {#if route.name === 'containers'}
          <Containers />
        {:else if route.name === 'container'}
          {#key route.id}
            <ContainerDetails id={route.id} tab={route.tab} />
          {/key}
        {:else if route.name === 'projectLogs'}
          {#key route.project}
            <ProjectLogs project={route.project} from={route.from} />
          {/key}
        {:else if route.name === 'images'}
          <Images />
        {:else if route.name === 'volumes'}
          <Volumes />
        {:else if route.name === 'projects'}
          <Projects />
        {/if}
      {/if}
    </div>
    {#if !layout.logsFullScreen}
      <RunPanel />
    {/if}
  </div>

  {#if !layout.logsFullScreen}
    <footer>
      <span class="engine">
        {#if version}
          <VersionPopover {version} />
          <UpdateChip />
          <span>·</span>
        {/if}
        {#if docker.connection === 'connected' && docker.engine}
          <span class="dot ok"></span>
          <span class="address" title="Docker Engine {docker.engine.version} · {docker.engine.host}">
            Docker Engine {docker.engine.version} · <span class="mono">{docker.engine.host}</span>
          </span>
        {:else if docker.connection === 'down'}
          <span class="dot down"></span>Not connected to Docker
        {:else}
          <span class="dot"></span>Connecting to Docker…
        {/if}
      </span>

      {#if hiddenRun}
        <button class="chip" title={runTitle(hiddenRun)} onclick={() => scenarios.show(hiddenRun.id)}>
          <Spinner size={10} /><span class="what">Running ·</span>Show output
        </button>
      {/if}

      {#if docker.connection === 'connected'}
        {#if section === 'containers'}
          <span>{docker.runningCount} running · {docker.stoppedCount} stopped</span>
          {#if route.name === 'containers'}
            <div class="grow"></div>
            <span title="All running containers, against all cores of the machine">
              Container CPU: {cpuText(containerUsage.cpu, containerUsage.cpuMax)}
            </span>
            <span>Container memory: {formatBytes(containerUsage.mem)}</span>
          {/if}
        {:else if section === 'images' && docker.images.loaded}
          <span title="Sum of image sizes; layers shared between images are counted for each">
            {plural(imageTotals.count, 'image')} · {formatBytes(imageTotals.size)}
          </span>
          {#if buildCache && buildCache.size > 0}
            <span
              title={buildCache.shared > 0
                ? `Besides ${formatBytes(buildCache.shared)} of layers that images share and count in their sizes`
                : 'Kept by Docker to make the next builds faster'}
            >
              Build cache: {formatBytes(buildCache.size)}
            </span>
          {/if}
          <div class="grow"></div>
          <span>Reclaimable: {formatBytes(imageTotals.reclaimable)}</span>
        {:else if section === 'volumes' && docker.volumes.loaded}
          <span>{plural(volumeTotals.count, 'volume')}{volumeTotals.sized ? ` · ${formatBytes(volumeTotals.size)}` : ''}</span>
          {#if volumeTotals.sized}
            <div class="grow"></div>
            <span>Reclaimable: {formatBytes(volumeTotals.reclaimable)}</span>
          {/if}
        {/if}
      {/if}
    </footer>
  {/if}
</div>

{#if scenarios.editing}
  {#key scenarios.editing}
    <ScenarioEditor draft={scenarios.editing} onclose={() => (scenarios.editing = null)} />
  {/key}
{/if}
{#if dependencyGraph.project}
  {#key dependencyGraph.project}
    <DependencyGraph project={dependencyGraph.project} onclose={() => dependencyGraph.close()} />
  {/key}
{/if}
{#if projects.form}
  {#key projects.form}
    <RunForm form={projects.form} onclose={() => (projects.form = null)} />
  {/key}
{/if}
{#if projects.removing}
  <RemoveProjectDialog
    res={projects.removing.res}
    app={{
      image: projects.removing.res.image,
      imageUsers: projects.removing.res.imageUsers ?? [],
      forget: projects.removing.forget,
    }}
    onclose={(choice) => void projects.closeRemove(choice)}
  />
{/if}
<ConfirmDialog />
<Toasts />
<!-- New notifications that no toast shows; the toasts are announced on their own. -->
<div class="sr-only" style:inset="0 auto auto 0" aria-live="polite">
  {#key notices.announced}<span>{notices.announced?.text ?? ''}</span>{/key}
</div>
{#if !layout.logsFullScreen}
  <UpdateToast />
{/if}

<style>
  .shell {
    height: 100%;
    display: flex;
    flex-direction: column;
  }

  .shell:global(.file-drop-target-active)::after {
    content: 'Drop a compose file or a Dockerfile to open it';
    position: fixed;
    inset: 8px;
    z-index: 40;
    display: flex;
    align-items: center;
    justify-content: center;
    border: 2px dashed var(--accent);
    border-radius: var(--radius-card);
    background: rgba(20, 22, 25, 0.85);
    color: var(--text-strong);
    font-size: 14px;
    pointer-events: none;
  }

  header {
    position: relative;
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 24px;
    padding: 0 20px;
    min-height: 52px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-bar);
  }

  /* Above the snow of Winter.svelte. */
  header > :global(*) {
    position: relative;
  }

  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    font-weight: 600;
    font-size: 14px;
  }

  nav {
    display: flex;
    gap: 4px;
    font-size: 13px;
  }

  nav a {
    padding: 16px 10px;
    color: var(--text-muted);
    border-bottom: 2px solid transparent;
  }

  nav a:hover {
    color: var(--text);
    text-decoration: none;
  }

  nav a.active {
    color: var(--text-strong);
    border-bottom-color: var(--accent);
  }

  .main {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }

  .content {
    flex: 1;
    min-height: 0;
    overflow: auto;
    display: flex;
    flex-direction: column;
  }

  footer {
    flex: none;
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 0 20px;
    min-height: 30px;
    white-space: nowrap;
    border-top: 1px solid var(--border);
    background: var(--bg-bar);
    font-size: 12px;
    color: var(--text-muted);
  }

  footer > * {
    flex: none;
  }

  /* One line at any width: the Docker address, last in its text, gives way first. */
  footer > .engine {
    flex: 0 1 auto;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .engine > :global(*) {
    flex: none;
  }

  .engine > .address {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--hollow);
  }

  .dot.ok {
    background: var(--green);
  }

  .dot.down {
    background: var(--error-text);
  }

  footer > .grow {
    flex: 1 1 0;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 2px 8px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-badge);
    background: var(--bg-button);
    color: var(--text-button);
    font: 12px var(--font-sans);
    cursor: pointer;
  }

  /* The spinner and the tooltip say it runs where the footer is tight. */
  @media (max-width: 1100px) {
    .chip .what {
      display: none;
    }
  }

  .chip:hover {
    background: var(--bg-button-hover);
    color: var(--text-strong);
  }
</style>
