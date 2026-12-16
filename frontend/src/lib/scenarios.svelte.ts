import { Events } from '@wailsio/runtime'
import { SvelteSet } from 'svelte/reactivity'
import { ScenarioDone, ScenarioOutput } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { Project, Service } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Run, Scenario } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
import { isRunning } from './containers'
import { docker } from './docker.svelte'
import { confirm, errorText, layout, toasts } from './ui.svelte'

// Lines a run keeps; a long build prints thousands.
const maxLines = 5000
const maxToastName = 40

export type RunAction = 'up' | 'stop' | 'up-all'

export type RunState = {
  id: string
  // Empty until the call that started the run has returned, or until
  // ScenarioRuns names it after a reload.
  scenario: string
  project: string
  action: RunAction
  done: boolean
  error: string
  // Cancel was pressed; the run may still end on its own.
  cancelling: boolean
}

// The services `docker compose up` of roots starts: roots and everything
// they depend on, directly or not. Mirrors compose.DependencyClosure in Go.
export function dependencyClosure(services: Service[], roots: string[]): Set<string> {
  const deps = new Map(services.map((s) => [s.name, s.dependsOn ?? []]))
  const seen = new Set<string>()
  const stack = [...roots]
  while (stack.length > 0) {
    const name = stack.pop()!
    if (seen.has(name)) continue
    seen.add(name)
    stack.push(...(deps.get(name) ?? []))
  }
  return seen
}

// The project's containers by service, from the containers list.
export function serviceStates(project: string): Map<string, string> {
  const out = new Map<string, string>()
  for (const c of docker.containers) {
    const labels = c.labels ?? {}
    if (labels['com.docker.compose.project'] !== project) continue
    const svc = labels['com.docker.compose.service']
    if (svc) out.set(svc, c.state)
  }
  return out
}

const verbs: Record<RunAction, string> = { up: 'Up', stop: 'Stop', 'up-all': 'Up all' }

// "Up · auth only", "Up all · shop". Up all names the project.
export function runTitle(run: { action: RunAction; scenario: string }, max = 0): string {
  const name = run.scenario || 'scenario'
  return `${verbs[run.action]} · ${max > 0 && name.length > max ? `${name.slice(0, max - 1)}…` : name}`
}

class Scenarios {
  items: Scenario[] = $state.raw([])
  loaded = $state(false)
  error = $state('')

  // Runs by ID, without their output: that lives in `lines`, outside the
  // reactive state, and `linesVersion` says it changed.
  runs: Record<string, RunState> = $state({})
  private lines = new Map<string, string[]>()
  linesVersion = $state(0)
  // The run the panel shows; null hides the panel.
  shown: string | null = $state(null)
  panelCollapsed = $state(false)
  // Projects whose run is being started: the call has not returned yet.
  private starting = new SvelteSet<string>()

  // The editor dialog's draft.
  editing: Scenario | null = $state.raw(null)

  private started = false

  start() {
    if (this.started) return
    this.started = true

    // Output and the end of a run can arrive before the call that started
    // it returns its ID: both create the run, and begin() fills it in.
    Events.On(ScenarioOutput, (ev) => {
      this.run(ev.data.runId)
      const id = ev.data.runId
      const lines = (this.lines.get(id) ?? []).concat(ev.data.lines ?? [])
      this.lines.set(id, lines.length > maxLines ? lines.slice(lines.length - maxLines) : lines)
      this.linesVersion++
    })
    Events.On(ScenarioDone, (ev) => {
      const run = this.run(ev.data.runId)
      run.done = true
      run.error = ev.data.error
      if (run.project) this.settle(run)
      // Unknown: a begin() that is still waiting may own it, else nobody.
      else if (this.starting.size === 0) this.drop(run.id)
    })

    void this.load()
    void this.loadRuns()
  }

  // Runs that were going before the window was reloaded: they hold their
  // projects in Go, so busy() has to see them.
  private async loadRuns() {
    let list: Run[]
    try {
      list = (await App.ScenarioRuns()) ?? []
    } catch {
      return
    }
    for (const r of list) {
      const run = this.run(r.id)
      if (run.project) continue
      run.scenario = r.name
      run.project = r.project
      run.action = r.action as RunAction
      if (run.done) this.settle(run)
    }
  }

  async load() {
    try {
      this.items = (await App.Scenarios()) ?? []
      this.error = ''
    } catch (err) {
      this.error = errorText(err)
    } finally {
      this.loaded = true
    }
  }

  private run(id: string): RunState {
    if (!this.runs[id]) {
      this.runs[id] = { id, scenario: '', project: '', action: 'up', done: false, error: '', cancelling: false }
    }
    return this.runs[id]
  }

  linesOf(id: string): string[] {
    return this.lines.get(id) ?? []
  }

  // The panel shows run id and is on screen.
  private visible(id: string): boolean {
    return this.shown === id && !layout.logsFullScreen
  }

  // A finished run that is not on screen says how it ended in a toast and
  // is dropped.
  private settle(run: RunState) {
    if (this.visible(run.id)) return
    const what = runTitle(run, maxToastName)
    if (run.error === 'cancelled') toasts.show(`${what}: cancelled`)
    else if (run.error) toasts.show(`${what} failed: ${run.error}`, 'error')
    else toasts.show(`${what}: done`)
    if (this.shown !== run.id) this.drop(run.id)
  }

  private drop(id: string) {
    delete this.runs[id]
    this.lines.delete(id)
  }

  of(project: string): Scenario[] {
    return this.items.filter((s) => s.project.name === project)
  }

  // A run of the project is starting or going; Go refuses a second one.
  busy(project: string): boolean {
    return this.starting.has(project) || Object.values(this.runs).some((r) => r.project === project && !r.done)
  }

  // The run of the project that is going, if any.
  activeRun(project: string): RunState | undefined {
    return Object.values(this.runs).find((r) => !r.done && r.project === project)
  }

  // The newest run that is going while the panel shows another one or
  // nothing: the footer leads to it.
  get hiddenRun(): RunState | undefined {
    return Object.values(this.runs)
      .filter((r) => !r.done && r.project !== '' && r.id !== this.shown)
      .sort((a, b) => Number(b.id) - Number(a.id))[0]
  }

  // Projects a new scenario can be made for: those with containers, and
  // those that already have scenarios.
  get projects(): Project[] {
    const byName = new Map<string, Project>()
    for (const g of docker.groups.items) if (!g.standalone) byName.set(g.project.name, g.project)
    for (const s of this.items) if (!byName.has(s.project.name)) byName.set(s.project.name, s.project)
    return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name))
  }

  async up(sc: Scenario) {
    await this.begin(sc.project.name, sc.name, 'up', () => App.RunScenario(sc.id))
  }

  async stop(sc: Scenario) {
    await this.begin(sc.project.name, sc.name, 'stop', () => App.StopScenario(sc.id))
  }

  // docker compose up -d for the project: every service without a profile.
  async upAll(project: Project) {
    await this.begin(project.name, project.name, 'up-all', () => App.UpAll(project))
  }

  private async begin(project: string, name: string, action: RunAction, call: () => Promise<string>) {
    if (this.busy(project)) return
    this.starting.add(project)
    try {
      const id = await call()
      const run = this.run(id)
      run.scenario = name
      run.project = project
      run.action = action
      this.show(id)
      // Ended before the call returned, while the logs fill the screen.
      if (run.done) this.settle(run)
    } catch (err) {
      toasts.error(err)
    } finally {
      this.starting.delete(project)
      // Ends of runs no window claimed, kept while a start was pending.
      if (this.starting.size === 0) {
        for (const r of Object.values(this.runs)) if (r.done && !r.project) this.drop(r.id)
      }
    }
  }

  show(id: string) {
    const prev = this.shown ? this.runs[this.shown] : undefined
    if (prev && prev.id !== id && prev.done) this.drop(prev.id)
    this.shown = id
    this.panelCollapsed = false
  }

  cancel(id: string) {
    const run = this.runs[id]
    if (!run || run.done || run.cancelling) return
    run.cancelling = true
    void App.CancelScenarioRun(id).catch((err) => toasts.error(err))
  }

  // Hides the panel. A finished run is dropped; a running one goes on, the
  // footer leads back to it and a toast says how it ended.
  closePanel() {
    const run = this.shown ? this.runs[this.shown] : undefined
    this.shown = null
    if (run?.done) this.drop(run.id)
  }

  edit(sc: Scenario) {
    this.editing = sc
  }

  create(project: Project | null) {
    this.editing = {
      id: '',
      name: '',
      project: project ?? { name: '', workingDir: '', configFiles: [] },
      services: [],
      stopOthers: false,
    }
  }

  async save(sc: Scenario): Promise<Scenario> {
    const saved = await App.SaveScenario(sc)
    await this.load()
    return saved
  }

  async remove(sc: Scenario) {
    const ok = await confirm.ask({
      title: 'Delete scenario?',
      message: `The scenario is deleted from Berth. Containers of ${sc.project.name} stay as they are.`,
      items: [sc.name],
      confirmLabel: 'Delete',
    })
    if (!ok) return
    try {
      await App.DeleteScenario(sc.id)
    } catch (err) {
      toasts.error(err)
    }
    await this.load()
  }
}

export const scenarios = new Scenarios()
