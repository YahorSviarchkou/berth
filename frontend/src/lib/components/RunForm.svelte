<!--
  The run form of a Dockerfile app: what Build & Run does. Smart defaults
  on top (name, ports from EXPOSE, build context), the rest under
  Advanced. Go builds the compose spec from it; Show the command gives the
  docker build and docker run equivalent.
-->
<script lang="ts">
  import type { CancellablePromise } from '@wailsio/runtime'
  import { untrack } from 'svelte'
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type {
    App as AppModel,
    KeyValue,
    Port,
    PortWarning,
    Stage,
    Volume,
  } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/apps'
  import { abbreviateHome } from '../format'
  import { normalizeName, projects, type RunFormState } from '../projects.svelte'
  import { scenarios } from '../scenarios.svelte'
  import { copyText, errorText } from '../ui.svelte'
  import Icon from './Icon.svelte'
  import Spinner from './Spinner.svelte'

  let { form, onclose }: { form: RunFormState; onclose: () => void } = $props()

  let dialog: HTMLDialogElement | undefined = $state()
  // The state seeds the form once; the dialog is created per state.
  const initial = untrack(() => $state.snapshot(form)) as RunFormState
  const base = initial.app
  const isNew = initial.isNew
  const info = initial.info
  const stages: Stage[] = info?.stages ?? []
  const named = stages.filter((s) => s.name)
  const argNames = info?.args ?? []

  let name = $state(base.name)
  let context = $state(base.context)
  let ports = $state<Port[]>((base.ports ?? []).map((p) => ({ ...p })))
  let publishAll = $state(base.publishAll)
  let env = $state<KeyValue[]>((base.env ?? []).map((kv) => ({ ...kv })))
  let envFile = $state(base.envFile)
  let volumes = $state<Volume[]>((base.volumes ?? []).map((v) => ({ ...v })))
  let buildArgs = $state<KeyValue[]>((base.buildArgs ?? []).map((kv) => ({ ...kv })))
  // The last stage by name is the default, the empty target.
  let target = $state(base.target.toLowerCase() === stages.at(-1)?.name ? '' : base.target)
  let restart = $state(base.restart || 'no')

  let saving = $state(false)
  let saveError = $state('')
  let tried = $state(false)

  // Advanced starts open when the saved app uses any of it.
  const advancedUsed =
    (base.env ?? []).length + (base.volumes ?? []).length + (base.buildArgs ?? []).length > 0 ||
    base.envFile ||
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
      context,
      ports: $state.snapshot(ports),
      publishAll,
      env: $state.snapshot(env),
      envFile,
      volumes: $state.snapshot(volumes),
      buildArgs: $state.snapshot(buildArgs),
      target,
      restart,
    }
  }

  $effect(() => {
    if (dialog && !dialog.open) dialog.showModal()
  })

  // Ports follow the target stage while they are as the Dockerfile set them.
  function stagePorts(t: string): Port[] {
    const st = t ? stages.find((s) => s.name === t.toLowerCase()) : stages[stages.length - 1]
    return (st?.expose ?? []).map((p) => ({ ...p }))
  }
  let fromStage = JSON.stringify(stagePorts(untrack(() => target)))

  function pickTarget(t: string) {
    if (JSON.stringify($state.snapshot(ports)) === fromStage) {
      ports = stagePorts(t)
      fromStage = JSON.stringify(ports)
    }
    target = t
  }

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

  let showCommand = $state(false)
  let command = $state('')
  let commandError = $state('')
  $effect(() => {
    if (!showCommand) return
    const d = draft()
    const t = setTimeout(async () => {
      try {
        command = await App.AppCommand(d)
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
      if (dir) context = dir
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

  async function save(action: 'app-up' | 'app-rebuild' | null) {
    if (saving) return
    tried = true
    if (!name.trim() || nameError) return
    saving = true
    saveError = ''
    try {
      await projects.save(draft(), action)
      close()
    } catch (err) {
      saveError = errorText(err)
    } finally {
      saving = false
    }
  }

  function onsubmit(e: SubmitEvent) {
    e.preventDefault()
    void save(isNew ? 'app-up' : created ? 'app-rebuild' : 'app-up')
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
    <p class="file">
      <Icon name="file" size={13} /><span class="mono" title={base.dockerfile}>{abbreviateHome(base.dockerfile)}</span>
    </p>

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
      {#if ports.length === 0}
        <span class="hint">{stages.length > 0 ? 'The Dockerfile exposes no ports.' : 'No ports published.'}</span>
      {/if}
      {#each warnings as w, i (`${i}:${w.port}`)}
        <span class="port-warning">{w.text}: the app may not start.</span>
      {/each}
      <button type="button" class="btn small add" onclick={() => ports.push({ host: '', container: '', protocol: 'tcp' })}>
        <Icon name="plus" size={13} />Add port
      </button>
    </div>

    <div class="field">
      <span>Build context</span>
      <div class="row">
        <span class="mono path" title={context}>{abbreviateHome(context)}</span>
        <button type="button" class="btn small" onclick={changeContext}>Change…</button>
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
        <span>Environment</span>
        {#if info?.envFile || envFile}
          <label class="check">
            <input type="checkbox" bind:checked={envFile} />Use <span class="mono">.env</span> next to the Dockerfile
          </label>
          {#if envFile}
            <span class="hint">Compose reads it and fills in <span class="mono">$VAR</span> and <span class="mono">${'{'}VAR{'}'}</span> in its values.</span>
          {/if}
        {/if}
        {#each env as kv, i (i)}
          <div class="row pairs">
            <input class="input mono" bind:value={kv.key} placeholder="NAME" aria-label="Variable name" spellcheck="false" />
            <span class="arrow">=</span>
            <input class="input mono" bind:value={kv.value} placeholder="value" aria-label="Value" spellcheck="false" />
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
      {#if commandError}
        <p class="field-error">{commandError}</p>
      {:else if command}
        <div class="cmd-box">
          <pre class="mono">{command}</pre>
          <button type="button" class="sib" aria-label="Copy the command" title="Copy" onclick={() => copyText(command)}>
            <Icon name="copy" size={13} />
          </button>
        </div>
        <p class="hint">Berth runs it as a one-service compose project, so the result is the same group on Containers.</p>
      {/if}
    </details>

    {#if saveError}<p class="warning">{saveError}</p>{/if}

    <div class="actions">
      <button type="button" class="btn" disabled={saving} onclick={close}>Cancel</button>
      {#if !isNew}
        <button
          type="button"
          class="btn"
          disabled={saving || busy}
          title={busy ? 'A run of this app is going' : undefined}
          onclick={() => save(null)}
        >
          Save
        </button>
      {/if}
      <button
        type="submit"
        class="btn primary"
        disabled={saving || busy}
        title={busy ? 'A run of this app is going' : undefined}
      >
        {#if saving}<Spinner />{/if}{isNew ? 'Build & Run' : created ? 'Save & rebuild' : 'Save & run'}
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

  .file {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--text-secondary);
    font-size: 12px;
    overflow-wrap: anywhere;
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
</style>
