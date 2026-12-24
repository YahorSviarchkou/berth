import { Events } from '@wailsio/runtime'
import { SvelteSet } from 'svelte/reactivity'
import { ScenarioDone, ScenarioOutput } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { Project, Service } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Container } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import type { Run, Scenario } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
import { exitCodeOf, isRunning } from './containers'
import { conditionCompleted, containersByService } from './depgraph.svelte'
import { docker } from './docker.svelte'
import { panelSize } from './runpanel.svelte'
import { confirm, errorText, layout, toasts } from './ui.svelte'

// Lines a run keeps; a long build prints thousands.
const maxLines = 5000
const maxToastName = 40
// Finished runs whose output is kept after it left the screen, so that a
// notification can lead back to it.
const keptRuns = 5
// Actions whose success is no notice; takesDown in internal/notices/text.go
// names the same ones.
const takesDown: RunAction[] = ['stop', 'app-stop', 'app-remove']

export type RunAction = 'up' | 'stop' | 'up-all' | AppAction
export type AppAction = 'app-up' | 'app-rebuild' | 'app-build' | 'app-run' | 'app-start' | 'app-stop' | 'app-remove'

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
export function dependencyClosure(services: Pick<Service, 'name' | 'dependsOn'>[], roots: string[]): Set<string> {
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

const allRun = (list: Container[]) => list.every((c) => isRunning(c.state))

// What a container's service depends on. Compose writes it on the container
// as "service:condition:restart" entries joined by commas.
function dependenciesOf(c: Container): { service: string; condition: string }[] {
  return (c.labels?.['com.docker.compose.depends_on'] ?? '')
    .split(',')
    .map((d) => d.split(':'))
    .filter(([service]) => service)
    .map(([service, condition = '']) => ({ service, condition }))
}

// The services that did their work and ended, such as a migration: others
// wait for them to complete, and every container of theirs exited with 0.
// Exit code 0 alone does not tell: many services end with it when stopped.
function completedServices(byService: Map<string, Container[]>): Set<string> {
  const awaited = [...byService.values()].flatMap((list) =>
    dependenciesOf(list[0])
      .filter((d) => d.condition === conditionCompleted)
      .map((d) => d.service),
  )
  return new Set(
    awaited.filter((s) => byService.get(s)?.every((c) => c.state === 'exited' && exitCodeOf(c.status) === 0)),
  )
}

// How many of the scenario's services run, all replicas of them, out of the
// known ones; how many completed, which are not among the known; and how
// many have no container at all (never created, or no longer in the compose
// files). running are the containers of its services that run.
export function scenarioCounts(sc: Scenario): {
  known: number
  up: number
  completed: number
  missing: number
  running: Container[]
} {
  const byService = containersByService(sc.project.name, docker.containers)
  const done = completedServices(byService)
  const services = sc.services ?? []
  const lists = services.filter((s) => !done.has(s)).flatMap((s) => [byService.get(s)].filter((l) => l !== undefined))
  const completed = services.filter((s) => done.has(s)).length
  return {
    known: lists.length,
    up: lists.filter(allRun).length,
    completed,
    missing: services.length - completed - lists.length,
    running: lists.flat().filter((c) => isRunning(c.state)),
  }
}

// Every service of the scenario runs or completed: Up would start nothing, only apply
// changes, so it is not offered as a start.
export function scenarioRunning(sc: Scenario): boolean {
  const n = scenarioCounts(sc)
  return n.known > 0 && n.missing === 0 && n.up === n.known
}

// Up of the scenario would stop something: it stops the others, and a
// service that is neither its own nor a dependency of its own runs.
export function stopsOthers(sc: Scenario): boolean {
  if (!sc.stopOthers) return false
  const byService = containersByService(sc.project.name, docker.containers)
  const services = [...byService].map(([name, list]) => ({
    name,
    dependsOn: dependenciesOf(list[0]).map((d) => d.service),
  }))
  const keep = dependencyClosure(services, sc.services ?? [])
  return [...byService].some(([name, list]) => !keep.has(name) && list.some((c) => isRunning(c.state)))
}

// Every service of the project that has containers runs or completed.
export function projectRunning(project: string): boolean {
  const byService = containersByService(project, docker.containers)
  const done = completedServices(byService)
  const lists = [...byService].filter(([name]) => !done.has(name)).map(([, list]) => list)
  return lists.length > 0 && lists.every(allRun)
}

// Folds runs of the same line into one with a count: compose prints some
// progress lines twice ("Network x Creating").
export function collapseRepeats(lines: string[]): string[] {
  const out: string[] = []
  let prev: string | undefined
  let n = 0
  const flush = () => {
    if (prev !== undefined) out.push(n > 1 && prev.trim() !== '' ? `${prev} ×${n}` : prev)
  }
  for (const l of lines) {
    if (l === prev) {
      n++
      continue
    }
    flush()
    prev = l
    n = 1
  }
  flush()
  return out
}

const verbs: Record<RunAction, string> = {
  up: 'Up',
  stop: 'Stop',
  'up-all': 'Up all',
  'app-up': 'Build & Run',
  'app-rebuild': 'Rebuild & restart',
  'app-build': 'Build image',
  'app-run': 'Run',
  'app-start': 'Start',
  'app-stop': 'Stop',
  'app-remove': 'Remove',
}

// "Up · auth only", "Up all · shop", "Build & Run · web". Up all and app
// runs name the project.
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
  private doneHandlers = new Set<(run: RunState) => void>()

  // Calls fn when a run ends.
  onDone(fn: (run: RunState) => void): () => void {
    this.doneHandlers.add(fn)
    return () => this.doneHandlers.delete(fn)
  }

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
      for (const fn of this.doneHandlers) fn(run)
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

  // The output of run id is on screen, or about to be: launch() shows a run
  // that ended before the call that started it returned.
  onScreen(id: string): boolean {
    return this.visible(id) || (this.starting.size > 0 && !this.runs[id]?.project)
  }

  // Berth still has the output of run id.
  has(id: string): boolean {
    return !!this.runs[id]?.project
  }

  // The panel shows run id and is on screen.
  private visible(id: string): boolean {
    return this.shown === id && !layout.logsFullScreen
  }

  // A run that ended off screen. How it ended is a notice, toast included,
  // which Go sends (notices.svelte.ts). A cancelled run and a stop or a
  // removal that worked have none: a toast here confirms them.
  private settle(run: RunState) {
    if (this.visible(run.id)) return
    const what = runTitle(run, maxToastName)
    if (run.error === 'cancelled') toasts.show(`${what}: cancelled`)
    else if (!run.error && takesDown.includes(run.action)) toasts.show(`${what}: done`)
    this.retire()
  }

  // Drops the finished runs that are off screen but the newest few. No
  // notice leads to a cancelled one.
  private retire() {
    const off = Object.values(this.runs)
      .filter((r) => r.done && r.project !== '' && r.id !== this.shown)
      .sort((a, b) => Number(b.id) - Number(a.id))
    let kept = 0
    for (const r of off) if (r.error === 'cancelled' || ++kept > keptRuns) this.drop(r.id)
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

  async up(sc: Scenario) {
    await this.launch(sc.project.name, sc.name, 'up', () => App.RunScenario(sc.id))
  }

  async stop(sc: Scenario) {
    await this.launch(sc.project.name, sc.name, 'stop', () => App.StopScenario(sc.id))
  }

  // docker compose up -d for the project: every service without a profile.
  async upAll(project: Project) {
    await this.launch(project.name, project.name, 'up-all', () => App.UpAll(project))
  }

  // Starts a run of the project through call, which returns its ID, and
  // shows it in the panel. It reports whether the run started. onError
  // takes a refusal first; when it returns false, a toast shows it.
  async launch(
    project: string,
    name: string,
    action: RunAction,
    call: () => Promise<string>,
    onError?: (err: unknown) => boolean,
  ): Promise<boolean> {
    if (this.busy(project)) return false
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
      return true
    } catch (err) {
      if (!onError?.(err)) toasts.error(err)
      return false
    } finally {
      this.starting.delete(project)
      // Ends of runs no window claimed, kept while a start was pending.
      if (this.starting.size === 0) {
        for (const r of Object.values(this.runs)) if (r.done && !r.project) this.drop(r.id)
      }
    }
  }

  show(id: string) {
    if (this.shown !== id) panelSize.expanded = false
    this.shown = id
    this.panelCollapsed = false
    this.retire()
  }

  cancel(id: string) {
    const run = this.runs[id]
    if (!run || run.done || run.cancelling) return
    run.cancelling = true
    void App.CancelScenarioRun(id).catch((err) => toasts.error(err))
  }

  // Hides the panel. A running run goes on, the footer leads back to it and
  // a notice says how it ended.
  closePanel() {
    this.shown = null
    panelSize.expanded = false
    this.retire()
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

  // Deletes every scenario of the project after a confirmation that names
  // them; exactly those go. stays: the project was opened with Open… and
  // keeps its card; any other leaves the Projects screen.
  async removeAll(project: Project, stays: boolean) {
    const list = this.of(project.name)
    if (list.length === 0) return
    const n = list.length === 1 ? '1 scenario' : `${list.length} scenarios`
    const ok = await confirm.ask({
      title: `Delete ${n} of ${project.name}?`,
      message: `The scenarios are deleted from Berth, and the project ${stays ? 'stays on' : 'leaves'} Projects. Containers are not touched.`,
      items: list.map((s) => s.name),
      confirmLabel: 'Delete',
    })
    if (!ok) return
    try {
      await App.DeleteScenarios(
        project.name,
        list.map((s) => s.id),
      )
      toasts.show(`Deleted ${n} of ${project.name}`)
    } catch (err) {
      toasts.error(err)
    }
    await this.load()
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
