import { Events } from '@wailsio/runtime'
import { ScenarioDone, ScenarioOutput } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { Project, Service } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Scenario } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
import { isRunning } from './containers'
import { docker } from './docker.svelte'
import { confirm, errorText, toasts } from './ui.svelte'

// Lines a run panel keeps; a long build prints thousands.
const maxLines = 5000

export type RunAction = 'up' | 'stop'

export type RunState = {
  id: string
  scenario: string
  project: string
  action: RunAction
  lines: string[]
  done: boolean
  error: string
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

export function runningCount(sc: Scenario): number {
  const states = serviceStates(sc.project.name)
  return (sc.services ?? []).filter((s) => isRunning(states.get(s) ?? '')).length
}

class Scenarios {
  items: Scenario[] = $state.raw([])
  loaded = $state(false)
  error = $state('')

  runs: Record<string, RunState> = $state({})
  // The run the panel shows; null hides the panel.
  shown: string | null = $state(null)

  // The editor dialog: a draft to edit, with the projects it may pick from
  // when the draft has none yet.
  editing: Scenario | null = $state.raw(null)

  private started = false

  start() {
    if (this.started) return
    this.started = true

    // Output and the end of a run can arrive before RunScenario returns its
    // ID, so both create the run when it is not known yet.
    Events.On(ScenarioOutput, (ev) => {
      const run = this.run(ev.data.runId)
      const lines = run.lines.concat(ev.data.lines ?? [])
      run.lines = lines.length > maxLines ? lines.slice(lines.length - maxLines) : lines
    })
    Events.On(ScenarioDone, (ev) => {
      const run = this.run(ev.data.runId)
      run.done = true
      run.error = ev.data.error
      if (this.shown !== run.id) {
        const what = `${run.action === 'up' ? 'Up' : 'Stop'} ${run.scenario}`
        if (run.error) toasts.show(`${what}: ${run.error}`, 'error')
        else toasts.show(`${what}: done`)
      }
    })

    void this.load()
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
      this.runs[id] = { id, scenario: '', project: '', action: 'up', lines: [], done: false, error: '' }
    }
    return this.runs[id]
  }

  of(project: string): Scenario[] {
    return this.items.filter((s) => s.project.name === project)
  }

  // A run of the project is going; Go refuses a second one.
  busy(project: string): boolean {
    return Object.values(this.runs).some((r) => r.project === project && !r.done)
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
    await this.begin(sc, 'up', () => App.RunScenario(sc.id))
  }

  async stop(sc: Scenario) {
    await this.begin(sc, 'stop', () => App.StopScenario(sc.id))
  }

  private async begin(sc: Scenario, action: RunAction, call: () => Promise<string>) {
    try {
      const id = await call()
      const run = this.run(id)
      run.scenario = sc.name
      run.project = sc.project.name
      run.action = action
      this.shown = id
    } catch (err) {
      toasts.error(err)
    }
  }

  cancel(runId: string) {
    void App.CancelScenarioRun(runId).catch((err) => toasts.error(err))
  }

  closePanel() {
    const run = this.shown ? this.runs[this.shown] : undefined
    // A finished run is dropped; a running one keeps going and toasts its end.
    if (run?.done) delete this.runs[run.id]
    this.shown = null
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
