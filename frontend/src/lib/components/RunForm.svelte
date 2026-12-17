<!--
  The run form of a Dockerfile app: what Build & Run does. Smart defaults
  on top (name, the Dockerfile and its build context, ports from EXPOSE),
  the rest under Advanced. Go builds the compose spec from it; Show the
  command gives the docker build and docker run equivalent.
-->
<script lang="ts">
  import type { CancellablePromise } from '@wailsio/runtime'
  import { untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type {
    App as AppModel,
    DockerfileChoice,
    EnvFilePreview,
    Info,
    KeyValue,
    Port,
    PortWarning,
    Stage,
    Volume,
  } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/apps'
  import { abbreviateHome, plural } from '../format'
  import { normalizeName, projects, type RunFormState } from '../projects.svelte'
  import { scenarios, type AppAction } from '../scenarios.svelte'
  import { confirm, copyText, errorText } from '../ui.svelte'
  import Icon from './Icon.svelte'
  import Spinner from './Spinner.svelte'

  let { form, onclose }: { form: RunFormState; onclose: () => void } = $props()

  let dialog: HTMLDialogElement | undefined = $state()
  // The state seeds the form once; the dialog is created per state.
  const initial = untrack(() => $state.snapshot(form)) as RunFormState
  const base = initial.app
  const isNew = initial.isNew

  // What the chosen Dockerfile declares; read again when another is chosen.
  let info = $state<Info | null>(initial.info)
  const stages: Stage[] = $derived(info?.stages ?? [])
  const named = $derived(stages.filter((s) => s.name))
  const argNames = $derived(info?.args ?? [])

  let name = $state(base.name)
  let dockerfile = $state(base.dockerfile)
  let context = $state(base.context)
  let ports = $state<Port[]>((base.ports ?? []).map((p) => ({ ...p })))
  let publishAll = $state(base.publishAll)
  let env = $state<KeyValue[]>((base.env ?? []).map((kv) => ({ ...kv })))
  let envFile = $state(base.envFilePath)
  let volumes = $state<Volume[]>((base.volumes ?? []).map((v) => ({ ...v })))
  let buildArgs = $state<KeyValue[]>((base.buildArgs ?? []).map((kv) => ({ ...kv })))
  // The last stage by name is the default, the empty target.
  const initialStages = initial.info?.stages ?? []
  let target = $state(base.target.toLowerCase() === initialStages.at(-1)?.name ? '' : base.target)
  let restart = $state(base.restart || 'no')

  let saving = $state<AppAction | 'save' | null>(null)
  let saveError = $state('')
  let tried = $state(false)

  // Advanced starts open when the saved app uses any of it.
  const advancedUsed =
    (base.env ?? []).length + (base.volumes ?? []).length + (base.buildArgs ?? []).length > 0 ||
    !!base.envFilePath ||
    base.publishAll ||
    !!base.target ||
    (base.restart !== '' && base.restart !== 'no')

  const normalized = $derived(normalizeName(name.trim()))
  const nameError = $derived.by(() => {
    if (!name.trim()) return tried ? 'Give the app a name.' : ''
    if (!normalized) return 'Use letters or digits: the name becomes the compose project name.'
    const other = projects.apps.find((a) => a.id !== base.id && a.name === normalized)
    return other ? `Another app is named ${normalized}.` : ''
  })

  const busy = $derived(!isNew && scenarios.busy(base.name))
  // A saved app with containers: saving offers to apply, and the name is
  // fixed, since the containers would stay behind under the old name.
  const created = $derived(!isNew && projects.containersOf(base.name).length > 0)

  function draft(): AppModel {
    return {
      ...base,
      name: normalized,
      dockerfile,
      context,
      ports: $state.snapshot(ports),
      publishAll,
      env: $state.snapshot(env),
      envFilePath: envFile,
      volumes: $state.snapshot(volumes),
      buildArgs: $state.snapshot(buildArgs),
      target,
      restart,
    }
  }

  $effect(() => {
    if (dialog && !dialog.open) dialog.showModal()
  })

  // The Dockerfiles of the build context, read when the form opens and
  // when the context changes; the app's own is always among them.
  let choices = $state<DockerfileChoice[]>([{ path: base.dockerfile, rel: base.dockerfile, outside: false }])
  let choicesNote = $state('')
  let dockerfileError = $state('')
  const chosen = $derived(choices.find((c) => c.path === dockerfile))

  // Scans can overlap (the form opening, then a new context): only the
  // latest one fills the list.
  let scans = 0
  async function scan(dir: string, switchInside: boolean) {
    const seq = ++scans
    try {
      const r = await App.Dockerfiles(dir, dockerfile)
      if (seq !== scans || dir !== context) return
      choices = r.files ?? []
      choicesNote = r.truncated ? 'Not every folder was searched: use Other file… for one not listed.' : ''
      // A new context that does not hold the chosen Dockerfile takes its
      // own; the old one stays in the list.
      const now = choices.find((c) => c.path === dockerfile)
      const inside = choices.find((c) => !c.outside)
      if (switchInside && now?.outside && inside) await useDockerfile(inside.path)
    } catch (err) {
      if (seq === scans) choicesNote = errorText(err)
    }
  }
  void scan(untrack(() => context), false)

  async function useDockerfile(path: string) {
    dockerfile = path
    dockerfileError = ''
    if (!choices.some((c) => c.path === path)) void scan(context, false)
    try {
      const next = await App.DockerfileInfo(path)
      if (dockerfile !== path) return
      info = next
      // From now on the ports stay as they are; the Dockerfile's own are
      // offered below them.
      fromStage = ''
      // A target the new Dockerfile has no stage for would fail the build.
      if (target && !(next.stages ?? []).some((s) => s.name === target.toLowerCase())) target = ''
    } catch (err) {
      if (dockerfile === path) dockerfileError = errorText(err)
    }
  }

  async function onDockerfile(e: Event & { currentTarget: HTMLSelectElement }) {
    const v = e.currentTarget.value
    if (v !== other) {
      await useDockerfile(v)
      return
    }
    // Back to the current choice until the dialog gives another.
    e.currentTarget.value = dockerfile
    try {
      const path = await App.PickDockerfile(context)
      if (path) await useDockerfile(path)
    } catch (err) {
      dockerfileError = errorText(err)
    }
  }
  const other = '\u0000other'

  // Ports follow the target stage while they are as the Dockerfile set them.
  function stagePorts(t: string): Port[] {
    const st = t ? stages.find((s) => s.name === t.toLowerCase()) : stages[stages.length - 1]
    return (st?.expose ?? []).map((p) => ({ ...p }))
  }
  let fromStage = JSON.stringify(untrack(() => stagePorts(target)))

  function pickTarget(t: string) {
    if (JSON.stringify($state.snapshot(ports)) === fromStage) {
      ports = stagePorts(t)
      fromStage = JSON.stringify(ports)
    }
    target = t
  }

  // Ports the target stage exposes that no row publishes yet.
  const offered = $derived(
    stagePorts(target).filter((p) => !ports.some((q) => q.container.trim() === p.container && (q.protocol || 'tcp') === p.protocol)),
  )

  // The host ports in use: checked a moment after the ports change, never
  // on a timer.
  let warnings = $state<PortWarning[]>([])
  let portCall: CancellablePromise<PortWarning[] | null> | null = null
  $effect(() => {
    const list = $state.snapshot(ports).filter((p) => p.host.trim() !== '')
    const t = setTimeout(async () => {
      void portCall?.cancel()
      if (list.length === 0) {
        warnings = []
        return
      }
      const c = App.CheckPorts(base.id, list)
      portCall = c
      try {
        const w = (await c) ?? []
        if (portCall === c) warnings = w
      } catch {
        // Ports that do not parse yet; Save says what is wrong.
        if (portCall === c) warnings = []
      }
    }, 400)
    return () => clearTimeout(t)
  })

  // The env file's variables, read again when the path changes. The file
  // is linked: compose reads it at every run, Berth keeps only the path.
  let preview = $state<EnvFilePreview | null>(null)
  let envError = $state('')
  let copyNote = $state('')
  const revealed = new SvelteSet<string>()
  $effect(() => {
    const path = envFile
    preview = null
    envError = ''
    copyNote = ''
    revealed.clear()
    if (!path) return
    let stale = false
    App.ReadEnvFile(path)
      .then((p) => {
        if (!stale) preview = p
      })
      .catch((err) => {
        if (!stale) envError = errorText(err)
      })
    return () => {
      stale = true
    }
  })
  const fileEntries = $derived(preview?.entries ?? [])
  const fileKeys = $derived(new Set(fileEntries.map((e) => e.key)))
  const rowKeys = $derived(new Set(env.map((kv) => kv.key.trim()).filter((k) => k !== '')))

  function toggle(key: string) {
    if (revealed.has(key)) revealed.delete(key)
    else revealed.add(key)
  }

  async function changeEnvFile() {
    try {
      const start = envFile ? envFile.replace(/[\\/][^\\/]*$/, '') : context
      const path = await App.PickEnvFile(start)
      if (path) envFile = path
    } catch (err) {
      saveError = errorText(err)
    }
  }

  // Copies the file's variables into rows, which win over the file. The
  // link stays; rows are kept in Berth's settings, the file is not, so
  // secrets stay in the file unless the user includes them. A row holds
  // one line, so a value over several lines stays in the file only.
  let includeSecrets = $state(false)
  async function copyIntoRows() {
    const copyable = fileEntries.filter((e) => !e.inherited && !e.value.includes('\n'))
    const kept = includeSecrets ? [] : copyable.filter((e) => e.secret).map((e) => e.key)
    const entries = copyable.filter((e) => includeSecrets || !e.secret)
    const multiline = fileEntries.filter((e) => !e.inherited && e.value.includes('\n')).map((e) => e.key)
    const taken = entries.filter((e) => rowKeys.has(e.key)).map((e) => e.key)
    const secrets = entries.filter((e) => e.secret).length
    if (entries.length === 0) {
      copyNote = kept.length > 0 ? `Nothing copied: secrets stay in the file (${kept.join(', ')}).` : 'Nothing to copy.'
      return
    }
    if (taken.length > 0 || kept.length > 0 || secrets > 0) {
      const parts: string[] = []
      if (taken.length > 0) parts.push(`Replaces the value of ${taken.join(', ')} in the rows.`)
      if (kept.length > 0) parts.push(`Secrets stay in the file: ${kept.join(', ')} (${plural(kept.length, 'value')}).`)
      const ok = await confirm.ask({
        title: `Copy ${plural(entries.length, 'variable')} into rows?`,
        message: parts.join(' '),
        items: entries.map((e) => e.key),
        warning: secrets > 0 ? `Stored in Berth's settings in plain text: ${plural(secrets, 'secret value')}.` : undefined,
        confirmLabel: 'Copy',
        tone: secrets > 0 ? 'danger' : 'primary',
      })
      if (!ok) return
    }
    for (const e of entries) {
      const row = env.find((kv) => kv.key.trim() === e.key)
      if (row) row.value = e.value
      else env.push({ key: e.key, value: e.value })
    }
    const notes: string[] = []
    if (kept.length > 0) notes.push(`Left in the file: ${kept.join(', ')}.`)
    if (multiline.length > 0) notes.push(`Not copied, a row holds one line: ${multiline.join(', ')}.`)
    const filled = entries.filter((e) => e.interpolated).map((e) => e.key)
    if (filled.length > 0) notes.push(`Rows take values as written: compose no longer fills in $ in ${filled.join(', ')}.`)
    copyNote = notes.join(' ')
  }

  let showCommand = $state(false)
  let buildOnlyCommand = $state(false)
  let command = $state('')
  let commandError = $state('')
  // Go prints a secret-looking row as a bare -e NAME (apps.Command).
  const secretRows = $derived(/ -e [^\s=']+(?=\s|$)/.test(command))
  $effect(() => {
    if (!showCommand) return
    const d = draft()
    const buildOnly = buildOnlyCommand
    const t = setTimeout(async () => {
      try {
        command = await App.AppCommand(d, buildOnly)
        commandError = ''
      } catch (err) {
        commandError = errorText(err)
      }
    }, 250)
    return () => clearTimeout(t)
  })

  async function changeContext() {
    try {
      const dir = await App.PickFolder('Choose the build context', context)
      if (dir && dir !== context) {
        context = dir
        await scan(dir, true)
      }
    } catch (err) {
      saveError = errorText(err)
    }
  }

  async function chooseFolder(v: Volume) {
    try {
      const dir = await App.PickFolder('Choose a folder to mount', v.source || context)
      if (dir) v.source = dir
    } catch (err) {
      saveError = errorText(err)
    }
  }

  async function save(action: AppAction | null) {
    if (saving) return
    tried = true
    if (!name.trim() || nameError) return
    saving = action ?? 'save'
    saveError = ''
    try {
      await projects.save(draft(), action)
      close()
    } catch (err) {
      saveError = errorText(err)
    } finally {
      saving = null
    }
  }

  const primaryAction = $derived<AppAction>(created ? 'app-rebuild' : 'app-up')

  function onsubmit(e: SubmitEvent) {
    e.preventDefault()
    void save(primaryAction)
  }

  function oncancel(e: Event) {
    e.preventDefault()
    if (!saving) close()
  }

  function close() {
    void portCall?.cancel()
    if (dialog?.open) dialog.close()
    onclose()
  }

  const restarts = [
    { value: 'no', label: 'No' },
    { value: 'unless-stopped', label: 'Unless stopped' },
    { value: 'always', label: 'Always' },
    { value: 'on-failure', label: 'On failure' },
  ]
</script>

<dialog class="confirm runform" bind:this={dialog} {oncancel} aria-labelledby="run-form-title">
  <form {onsubmit}>
    <h2 id="run-form-title">{isNew ? 'Run a Dockerfile' : `Run settings of ${base.name}`}</h2>

    <label class="field">
      <span>Name</span>
      <!-- svelte-ignore a11y_autofocus -->
      <input
        class="input"
        class:invalid={!!nameError}
        bind:value={name}
        oninput={() => (saveError = '')}
        readonly={created || busy}
        title={busy ? 'A run of this app is going' : created ? "Remove the app's containers to rename it" : undefined}
        autofocus={isNew}
        maxlength="63"
        spellcheck="false"
        aria-invalid={!!nameError}
        aria-describedby="run-name-hint"
      />
      <span id="run-name-hint" class:field-error={!!nameError} class:hint={!nameError}>
        {#if nameError}
          {nameError}
        {:else if busy}
          A run of this app is going: wait for it to end to change its settings.
        {:else if created}
          Remove the app's containers to rename it.
        {:else if normalized !== name}
          Compose project name: <span class="mono">{normalized}</span>
        {:else}
          The compose project name; the container is <span class="mono">{normalized}-app-1</span>.
        {/if}
      </span>
    </label>

    <div class="cols files">
      <label class="field">
        <span>Dockerfile</span>
        <select class="input mono" value={dockerfile} onchange={onDockerfile} title={dockerfile}>
          {#each choices as c (c.path)}
            <option value={c.path}>{c.outside ? abbreviateHome(c.rel) : c.rel}</option>
          {/each}
          <option value={other}>Other file…</option>
        </select>
        {#if dockerfileError}
          <span class="field-error">{dockerfileError}</span>
        {:else if chosen?.outside}
          <span class="hint">Outside the build context: docker builds it, with the context as set.</span>
        {:else if choicesNote}
          <span class="hint">{choicesNote}</span>
        {/if}
      </label>
      <div class="field">
        <span>Build context</span>
        <div class="row">
          <span class="mono path" title={context}>{abbreviateHome(context)}</span>
          <button type="button" class="btn small" onclick={changeContext}>Change…</button>
        </div>
      </div>
    </div>

    <div class="field">
      <span>Ports <span class="sub">host → container</span></span>
      {#each ports as p, i (i)}
        <div class="row ports">
          <input class="input mono" bind:value={p.host} placeholder="auto" aria-label="Host port" spellcheck="false" />
          <span class="arrow">→</span>
          <input class="input mono" bind:value={p.container} placeholder="8080" aria-label="Container port" spellcheck="false" />
          <select class="input" bind:value={p.protocol} aria-label="Protocol">
            <option value="tcp">tcp</option>
            <option value="udp">udp</option>
          </select>
          <button type="button" class="ib" aria-label="Remove port" title="Remove" onclick={() => ports.splice(i, 1)}>
            <Icon name="close" size={14} />
          </button>
        </div>
      {/each}
      {#if ports.length === 0 && offered.length === 0}
        <span class="hint">{stages.length > 0 ? 'The Dockerfile exposes no ports.' : 'No ports published.'}</span>
      {/if}
      {#each warnings as w, i (`${i}:${w.port}`)}
        <span class="port-warning">{w.text}: the app may not start.</span>
      {/each}
      <div class="row wrap">
        <button type="button" class="btn small add" onclick={() => ports.push({ host: '', container: '', protocol: 'tcp' })}>
          <Icon name="plus" size={13} />Add port
        </button>
        {#if offered.length > 0}
          <span class="hint">The Dockerfile exposes</span>
          {#each offered as p (`${p.container}/${p.protocol}`)}
            <button
              type="button"
              class="btn small chip mono"
              title="Publish it on the same host port"
              onclick={() => ports.push({ ...p })}
            >
              <Icon name="plus" size={12} />{p.container}/{p.protocol}
            </button>
          {/each}
        {/if}
      </div>
    </div>

    <details class="advanced" open={advancedUsed}>
      <summary>Advanced</summary>

      <div class="field">
        <span>Network</span>
        <label class="check">
          <input type="checkbox" bind:checked={publishAll} />Publish on all interfaces
        </label>
        <span class="hint">
          {publishAll
            ? 'Other machines on the network can reach the ports.'
            : 'Off: the ports listen on the IPv4 loopback (127.0.0.1) only, so only this machine reaches them.'}
        </span>
      </div>

      <div class="field">
        <span>Env file</span>
        {#if envFile}
          <div class="row">
            <span class="mono path" title={envFile}>{abbreviateHome(envFile)}</span>
            <button type="button" class="btn small" onclick={changeEnvFile}>Change…</button>
            <button
              type="button"
              class="ib"
              aria-label="Remove the env file"
              title="Remove: the app no longer reads the file, which stays where it is"
              onclick={() => (envFile = '')}
            >
              <Icon name="close" size={14} />
            </button>
          </div>
          {#if envError}
            <span class="field-error">{envError}</span>
          {:else if preview}
            {#if fileEntries.length > 0}
              <div class="preview">
                {#each fileEntries as e (e.key)}
                  <div class="entry" class:overridden={rowKeys.has(e.key)}>
                    <span class="mono key" title="Line {e.line}">{e.key}</span>
                    <span class="mono value">
                      {#if e.inherited}
                        <span class="muted">from Berth's environment, if set</span>
                      {:else if e.secret && !revealed.has(e.key)}
                        <span class="muted">••••••••••</span>
                      {:else}
                        {e.value}
                      {/if}
                    </span>
                    <span class="tags">
                      {#if e.interpolated}<span class="tag" title="Compose fills in ${'{'}VAR{'}'} and $VAR at run time">${'{'}…{'}'}</span>{/if}
                      {#if rowKeys.has(e.key)}<span class="tag warn" title="A row below sets it, and wins">overridden</span>{/if}
                    </span>
                    {#if e.secret && !e.inherited}
                      <button
                        type="button"
                        class="sib"
                        aria-label={revealed.has(e.key) ? 'Hide value' : 'Reveal value'}
                        title={revealed.has(e.key) ? 'Hide value' : 'Reveal value'}
                        onclick={() => toggle(e.key)}
                      >
                        <Icon name={revealed.has(e.key) ? 'eye-off' : 'eye'} size={13} />
                      </button>
                    {:else}
                      <span></span>
                    {/if}
                  </div>
                {/each}
              </div>
            {:else if !preview.error}
              <span class="hint">The file sets no variables.</span>
            {/if}
            {#if preview.error}
              <span class="field-error">Berth cannot read all of it: {preview.error}. Compose checks it again before a run.</span>
            {/if}
            {#if fileEntries.some((e) => e.interpolated)}
              <span class="hint"
                >Compose fills in <span class="mono">${'{'}VAR{'}'}</span> and <span class="mono">$VAR</span> at every run, from this file, from
                <span class="mono">.env</span> in the build context, which compose reads for that alone, and from Berth's environment.</span
              >
            {/if}
            <div class="row wrap">
              <button
                type="button"
                class="btn small"
                disabled={fileEntries.every((e) => e.inherited)}
                title="Copy the variables into rows below. Rows are kept in Berth's settings; the link stays until you remove it."
                onclick={copyIntoRows}
              >
                <Icon name="copy" size={13} />Copy into rows
              </button>
              {#if fileEntries.some((e) => e.secret && !e.inherited)}
                <label class="check"><input type="checkbox" bind:checked={includeSecrets} />Include secret values</label>
              {/if}
              <span class="hint">Linked, not copied: compose reads the file again at every build and run.</span>
            </div>
            {#if includeSecrets}
              <span class="port-warning">Copied secrets are stored in plain text in Berth's settings; left in the file, they are not.</span>
            {/if}
            {#if copyNote}<span class="port-warning">{copyNote}</span>{/if}
          {/if}
        {:else}
          <div class="row wrap">
            <span class="hint">None.</span>
            {#if info?.suggestedEnvFile}
              <button
                type="button"
                class="linkish mono"
                title={info.suggestedEnvFile}
                onclick={() => (envFile = info?.suggestedEnvFile ?? '')}
              >
                Use {info.suggestedEnvFileRel}
              </button>
            {/if}
            <button type="button" class="btn small" onclick={changeEnvFile}>Choose…</button>
          </div>
        {/if}
      </div>

      <div class="field">
        <span>Environment {#if envFile}<span class="sub">rows win over the env file</span>{/if}</span>
        {#each env as kv, i (i)}
          <div class="row pairs">
            <input class="input mono" bind:value={kv.key} placeholder="NAME" aria-label="Variable name" spellcheck="false" />
            <span class="arrow">=</span>
            <input class="input mono" bind:value={kv.value} placeholder="value" aria-label="Value" spellcheck="false" />
            {#if fileKeys.has(kv.key.trim())}
              <span class="tag warn" title="The env file sets it too; this row wins">overrides</span>
            {/if}
            <button type="button" class="ib" aria-label="Remove variable" title="Remove" onclick={() => env.splice(i, 1)}>
              <Icon name="close" size={14} />
            </button>
          </div>
        {/each}
        <button type="button" class="btn small add" onclick={() => env.push({ key: '', value: '' })}>
          <Icon name="plus" size={13} />Add variable
        </button>
      </div>

      <div class="field">
        <span>Volumes</span>
        {#each volumes as v, i (i)}
          <div class="row volumes">
            <select class="input" bind:value={v.kind} aria-label="Mount kind">
              <option value="bind">Folder</option>
              <option value="volume">Volume</option>
            </select>
            {#if v.kind === 'bind'}
              <div class="source">
                <input class="input mono" bind:value={v.source} placeholder="host folder" aria-label="Host folder" spellcheck="false" />
                <button type="button" class="btn small" onclick={() => chooseFolder(v)}>Choose…</button>
              </div>
            {:else}
              <input class="input mono" bind:value={v.source} placeholder="volume name" aria-label="Volume name" spellcheck="false" />
            {/if}
            <span class="arrow">→</span>
            <input class="input mono" bind:value={v.target} placeholder="/path/in/container" aria-label="Container path" spellcheck="false" />
            <label class="check ro" title="Mount read-only"><input type="checkbox" bind:checked={v.readOnly} />ro</label>
            <button type="button" class="ib" aria-label="Remove volume" title="Remove" onclick={() => volumes.splice(i, 1)}>
              <Icon name="close" size={14} />
            </button>
          </div>
        {/each}
        <button type="button" class="btn small add" onclick={() => volumes.push({ kind: 'bind', source: '', target: '', readOnly: false })}>
          <Icon name="plus" size={13} />Add volume
        </button>
      </div>

      <div class="field">
        <span>Build args</span>
        {#each buildArgs as kv, i (i)}
          <div class="row pairs">
            <input class="input mono" bind:value={kv.key} list="run-form-args" placeholder="ARG" aria-label="Build arg name" spellcheck="false" />
            <span class="arrow">=</span>
            <input class="input mono" bind:value={kv.value} placeholder="value" aria-label="Value" spellcheck="false" />
            <button type="button" class="ib" aria-label="Remove build arg" title="Remove" onclick={() => buildArgs.splice(i, 1)}>
              <Icon name="close" size={14} />
            </button>
          </div>
        {/each}
        <datalist id="run-form-args">
          {#each argNames as a (a)}<option value={a}></option>{/each}
        </datalist>
        <button type="button" class="btn small add" onclick={() => buildArgs.push({ key: '', value: '' })}>
          <Icon name="plus" size={13} />Add build arg{argNames.length > 0 ? ` (${argNames.join(', ')})` : ''}
        </button>
      </div>

      <div class="cols">
        <label class="field">
          <span>Target stage</span>
          <select
            class="input"
            value={target}
            onchange={(e) => pickTarget(e.currentTarget.value)}
            disabled={named.length === 0 && !target}
          >
            <option value="">Last stage{stages.at(-1)?.name ? ` (${stages.at(-1)?.name})` : ''}</option>
            {#each named.slice(0, stages.at(-1)?.name ? -1 : undefined) as st (st.name)}
              <option value={st.name}>{st.name}</option>
            {/each}
            {#if target && !named.some((s) => s.name === target.toLowerCase())}
              <option value={target}>{target} (not in the Dockerfile)</option>
            {/if}
          </select>
        </label>
        <label class="field">
          <span>Restart</span>
          <select class="input" bind:value={restart}>
            {#each restarts as r (r.value)}<option value={r.value}>{r.label}</option>{/each}
          </select>
        </label>
      </div>
    </details>

    <details class="command" bind:open={showCommand}>
      <summary>Show the command</summary>
      <div class="segmented" role="group" aria-label="Which command">
        <button type="button" class:on={!buildOnlyCommand} aria-pressed={!buildOnlyCommand} onclick={() => (buildOnlyCommand = false)}>
          Build & Run
        </button>
        <button type="button" class:on={buildOnlyCommand} aria-pressed={buildOnlyCommand} onclick={() => (buildOnlyCommand = true)}>
          Build only
        </button>
      </div>
      {#if commandError}
        <p class="field-error">{commandError}</p>
      {:else if command}
        <div class="cmd-box">
          <pre class="mono">{command}</pre>
          <button type="button" class="sib" aria-label="Copy the command" title="Copy" onclick={() => copyText(command)}>
            <Icon name="copy" size={13} />
          </button>
        </div>
        <p class="hint">
          {#if buildOnlyCommand}
            Builds the image Run starts later; no container is created.
          {:else}
            Berth runs it as a one-service compose project, so the result is the same group on Containers.
            {#if envFile}docker run reads the env file literally: quotes stay and <span class="mono">${'{'}VAR{'}'}</span> is not filled in.{/if}
            {#if secretRows}Secret rows print as <span class="mono">-e NAME</span>, without the value: export them in the shell first.{/if}
          {/if}
        </p>
      {/if}
    </details>

    {#if saveError}<p class="warning">{saveError}</p>{/if}

    <div class="actions">
      <button type="button" class="btn" disabled={!!saving} onclick={close}>Cancel</button>
      {#if !isNew}
        <button
          type="button"
          class="btn"
          disabled={!!saving || busy}
          title={busy ? 'A run of this app is going' : undefined}
          onclick={() => save(null)}
        >
          {#if saving === 'save'}<Spinner />{/if}Save
        </button>
      {/if}
      <button
        type="button"
        class="btn"
        disabled={!!saving || busy}
        title={busy
          ? 'A run of this app is going'
          : created
            ? 'Save and build the image; the container keeps running until you restart it'
            : 'Save and build the image without creating a container'}
        onclick={() => save('app-build')}
      >
        {#if saving === 'app-build'}<Spinner />{/if}Build only
      </button>
      <button
        type="submit"
        class="btn primary"
        disabled={!!saving || busy}
        title={busy ? 'A run of this app is going' : undefined}
      >
        {#if saving === primaryAction}<Spinner />{/if}{isNew ? 'Build & Run' : created ? 'Save & rebuild' : 'Save & run'}
      </button>
    </div>
  </form>
</dialog>

<style>
  dialog.runform {
    width: min(640px, calc(100vw - 48px));
    margin: max(24px, 6vh) auto auto;
    max-height: calc(100vh - 2 * max(24px, 6vh));
    overflow: auto;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 14px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .sub {
    margin-left: 4px;
    font-size: 11px;
  }

  .input {
    height: 30px;
    padding: 0 8px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-input);
    color: var(--text);
    font: 13px var(--font-sans);
    min-width: 0;
  }

  .input.mono {
    font: 12px var(--font-mono);
  }

  .input:focus {
    outline: none;
    border-color: var(--accent);
  }

  .input[readonly] {
    color: var(--text-muted);
    cursor: default;
  }

  .input.invalid {
    border-color: var(--border-danger);
  }

  .input option {
    color: var(--text);
  }

  .row {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .ports .input:not(select) {
    width: 110px;
  }

  .pairs .input:first-child {
    width: 38%;
  }

  .pairs .input:nth-child(3) {
    flex: 1;
  }

  .volumes select {
    width: 84px;
    flex: none;
  }

  .volumes > .input:not(select),
  .source {
    flex: 1;
    min-width: 0;
  }

  .source {
    display: flex;
    gap: 6px;
  }

  .source .input {
    flex: 1;
  }

  .arrow {
    color: var(--text-muted);
  }

  .add {
    align-self: flex-start;
    gap: 4px;
  }

  .path {
    flex: 1;
    min-width: 0;
    color: var(--text);
    overflow-wrap: anywhere;
  }

  .hint {
    color: var(--text-muted);
    font-size: 12px;
  }

  .field-error {
    color: var(--error-text);
    font-size: 12px;
  }

  .port-warning {
    color: var(--warn-text);
  }

  .check {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--text);
    cursor: pointer;
  }

  .check input {
    accent-color: var(--accent);
  }

  .ro {
    flex: none;
    color: var(--text-muted);
  }

  details {
    margin-bottom: 12px;
    font-size: 12px;
  }

  summary {
    margin-bottom: 10px;
    color: var(--text-secondary);
    cursor: pointer;
    user-select: none;
  }

  .advanced {
    padding-bottom: 2px;
    border-bottom: 1px solid var(--border);
  }

  .cols {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }

  .cmd-box {
    position: relative;
  }

  .cmd-box pre {
    margin: 0 0 6px;
    padding: 8px 36px 8px 10px;
    border: 1px solid var(--border);
    border-radius: var(--radius-control);
    background: var(--bg-code);
    color: var(--text-code);
    font-size: 12px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .cmd-box .sib {
    position: absolute;
    top: 6px;
    right: 6px;
  }

  .warning {
    margin-top: 8px;
    font-size: 12px;
  }

  .files {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  }

  .row.wrap {
    flex-wrap: wrap;
  }

  .chip {
    gap: 2px;
    padding: 0 8px;
  }

  .linkish {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-size: 12px;
    cursor: pointer;
    text-decoration: underline;
    text-underline-offset: 2px;
  }

  .preview {
    display: flex;
    flex-direction: column;
    max-height: 180px;
    overflow: auto;
    border: 1px solid var(--border);
    border-radius: var(--radius-control);
  }

  .entry {
    display: grid;
    grid-template-columns: minmax(0, 34%) minmax(0, 1fr) auto 24px;
    align-items: center;
    gap: 8px;
    min-height: 28px;
    padding: 2px 6px 2px 10px;
    border-bottom: 1px solid var(--border-row);
    color: var(--text);
  }

  .entry:last-child {
    border-bottom: 0;
  }

  .entry.overridden .key,
  .entry.overridden .value {
    color: var(--text-muted);
    text-decoration: line-through;
  }

  .key,
  .value {
    font-size: 12px;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .muted {
    color: var(--text-muted);
  }

  .tags {
    display: flex;
    gap: 4px;
  }

  .tag {
    flex: none;
    padding: 0 6px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-small);
    color: var(--text-muted);
    font-size: 11px;
    line-height: 18px;
    white-space: nowrap;
  }

  .tag.warn {
    border-color: var(--warn-text);
    color: var(--warn-text);
  }

  .segmented {
    display: inline-flex;
    margin-bottom: 8px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    overflow: hidden;
  }

  .segmented button {
    height: 26px;
    padding: 0 10px;
    border: 0;
    background: transparent;
    color: var(--text-secondary);
    font: 12px var(--font-sans);
    cursor: pointer;
  }

  .segmented button.on {
    background: var(--bg-button-hover);
    color: var(--text-strong);
  }
</style>
