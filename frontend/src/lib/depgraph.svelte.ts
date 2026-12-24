import type { GraphEdge, Project } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Container } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import { composeProject, composeService, exitCodeOf, healthOf, issueOf } from './containers'

// Conditions as compose names them; mirrors the constants in internal/compose.
export const conditionStarted = 'service_started'
export const conditionHealthy = 'service_healthy'
export const conditionCompleted = 'service_completed_successfully'

// What a container of a service, or the service as a whole, shows in the
// graph, from the live list.
export type Phase =
  | 'none' // no container
  | 'created' // created, not started: compose may be waiting for its dependencies
  | 'restarting'
  | 'health' // running, health check not passed yet
  | 'running' // running, no health check
  | 'healthy'
  | 'unhealthy'
  | 'completed' // a one-shot dependency that exited 0
  | 'exited' // exited 0 or by a stop, or paused, removing: not a failure
  | 'failed' // failed as in the containers list, or a one-shot that did not exit 0

export type Replica = { container: Container; phase: Phase; exitCode: number | null }

export type Live = {
  // The containers of the service, more than one when it is scaled.
  replicas: Replica[]
  // The replica furthest from being up, which stands for the service: its
  // phase colours the node, and a click opens it. Null without containers.
  worst: Replica | null
  phase: Phase
  // Other services wait for this one to complete.
  oneShot: boolean
}

// oneShot says other services wait for this one to complete.
export function phaseOf(c: Container, oneShot: boolean): Phase {
  switch (c.state) {
    case 'created':
      return 'created'
    case 'restarting':
      return 'restarting'
    case 'running': {
      const h = healthOf(c.status)
      if (h === 'starting') return 'health'
      if (h === 'healthy') return 'healthy'
      if (h === 'unhealthy') return 'unhealthy'
      return 'running'
    }
    case 'exited': {
      const code = exitCodeOf(c.status)
      // Services that wait for a one-shot take any code but 0 as a failure.
      if (issueOf(c.state, code, null) === 'failed' || (oneShot && code)) return 'failed'
      return oneShot ? 'completed' : 'exited'
    }
    case 'dead':
      return 'failed'
    default:
      return 'exited'
  }
}

function replicaText({ container, phase, exitCode }: Replica): string {
  switch (phase) {
    case 'none':
      return 'no container'
    case 'created':
      return 'created'
    case 'restarting':
      return 'restarting…'
    case 'health':
      return 'waiting for health'
    case 'running':
      return 'running'
    case 'healthy':
      return 'healthy'
    case 'unhealthy':
      return 'unhealthy'
    case 'completed':
      return 'completed (exit 0)'
    case 'failed':
      return exitCode !== null ? `exited (${exitCode})` : container.state
    case 'exited':
      return container.state === 'exited' ? `exited (${exitCode ?? 0})` : container.state
  }
}

// The state of the service; replicas in different states are counted against
// the one all of them should reach: "1 of 2 healthy".
export function phaseText(l: Live): string {
  if (!l.worst) return 'no container'
  if (l.replicas.every((r) => r.phase === l.phase)) return replicaText(l.worst)
  const phases = l.replicas.map((r) => r.phase)
  const checked = phases.some((p) => p === 'healthy' || p === 'unhealthy' || p === 'health')
  const goal: Phase = l.oneShot ? 'completed' : checked ? 'healthy' : 'running'
  return `${phases.filter((p) => p === goal).length} of ${phases.length} ${goal}`
}

// "shop-api-1 healthy, shop-api-2 unhealthy", for the tooltip.
export function replicasText(l: Live): string {
  return l.replicas.map((r) => `${r.container.name} ${replicaText(r)}`).join(', ')
}

// The project's containers by service, one-off `compose run` and hook
// containers left out; replicas in name order.
export function containersByService(project: string, containers: Container[]): Map<string, Container[]> {
  const out = new Map<string, Container[]>()
  for (const c of containers) {
    if (composeProject(c.labels) !== project) continue
    const svc = composeService(c.labels)
    if (!svc) continue
    const list = out.get(svc) ?? []
    list.push(c)
    out.set(svc, list)
  }
  for (const list of out.values()) list.sort((a, b) => a.name.localeCompare(b.name))
  return out
}

// From what needs a look to what is well.
const severity: Phase[] = [
  'failed',
  'unhealthy',
  'restarting',
  'exited',
  'created',
  'health',
  'running',
  'healthy',
  'completed',
]

// list in name order, as containersByService gives it: the first of the
// worst replicas stands for the service.
export function liveOf(list: Container[] | undefined, oneShot: boolean): Live {
  const replicas = (list ?? []).map((c) => ({ container: c, phase: phaseOf(c, oneShot), exitCode: exitCodeOf(c.status) }))
  const phase = severity.find((p) => replicas.some((r) => r.phase === p))
  const worst = replicas.find((r) => r.phase === phase) ?? null
  return { replicas, worst, phase: phase ?? 'none', oneShot }
}

// met: the dependency has reached the condition. waiting: the dependent
// sits created while compose waits for it. failed: it waits for something
// that will not come. idle: nothing is going on.
export type EdgeState = 'met' | 'waiting' | 'failed' | 'idle'

function conditionMet(condition: string, dep: Replica): boolean {
  switch (condition) {
    case conditionHealthy:
      return dep.phase === 'healthy'
    case conditionCompleted:
      return dep.phase === 'completed' || (dep.phase === 'exited' && dep.exitCode === 0)
    default:
      // Started once is enough, even if it has exited since.
      return dep.phase !== 'created'
  }
}

// Met once every replica of the dependency meets the condition.
export function edgeState(e: GraphEdge, from: Live, to: Live): EdgeState {
  const short = from.replicas.filter((r) => !conditionMet(e.condition, r))
  if (from.replicas.length > 0 && short.length === 0) return 'met'
  if (!to.replicas.some((r) => r.phase === 'created')) return 'idle'
  const hopeless = short.some(
    (r) =>
      r.phase === 'failed' ||
      (e.condition === conditionHealthy && r.phase === 'unhealthy') ||
      (e.condition !== conditionStarted && r.phase === 'exited'),
  )
  return hopeless ? 'failed' : 'waiting'
}

// The edge label: only conditions other than service_started have one.
export function conditionLabel(condition: string): string {
  if (condition === conditionHealthy) return 'healthy'
  if (condition === conditionCompleted) return 'completed'
  return ''
}

// service, everything it depends on and everything that depends on it,
// directly or not, with the edges along those chains.
export function chainOf(service: string, edges: GraphEdge[]): { nodes: Set<string>; edges: Set<GraphEdge> } {
  const walk = (start: string, next: (e: GraphEdge) => string, prev: (e: GraphEdge) => string) => {
    const seen = new Set<string>([start])
    const stack = [start]
    while (stack.length > 0) {
      const n = stack.pop()!
      for (const e of edges) {
        if (prev(e) !== n) continue
        const m = next(e)
        if (!seen.has(m)) {
          seen.add(m)
          stack.push(m)
        }
      }
    }
    return seen
  }
  const up = walk(service, (e) => e.from, (e) => e.to)
  const down = walk(service, (e) => e.to, (e) => e.from)
  const onChain = new Set<GraphEdge>()
  for (const e of edges) {
    if ((up.has(e.from) && up.has(e.to)) || (down.has(e.from) && down.has(e.to))) onChain.add(e)
  }
  return { nodes: new Set([...up, ...down]), edges: onChain }
}

// Zoom and pan of the graph: the plane is drawn at scale k, moved by
// (x, y) in the view.
export type View = { k: number; x: number; y: number }

export const minZoom = 0.25
export const maxZoom = 3
// Fit may go below minZoom, so a project of fifty services still fits.
export const minFitZoom = 0.1

export function clampZoom(k: number, lo = minZoom): number {
  return Math.min(maxZoom, Math.max(lo, k))
}

// The whole plane (w × h) centred in the view (vw × vh), shrunk to fit but
// never enlarged past 100%: a small graph opens at its own size.
export function fitView(w: number, h: number, vw: number, vh: number, margin = 16): View {
  const k = clampZoom(Math.min(1, (vw - 2 * margin) / w, (vh - 2 * margin) / h), minFitZoom)
  return { k, x: (vw - w * k) / 2, y: (vh - h * k) / 2 }
}

// v moved so that at least `edge` px of the plane stay in the view: a pan
// can never lose the graph.
export function keepInView(v: View, w: number, h: number, vw: number, vh: number, edge = 48): View {
  const ex = Math.min(edge, w * v.k)
  const ey = Math.min(edge, h * v.k)
  return {
    k: v.k,
    x: Math.min(vw - ex, Math.max(ex - w * v.k, v.x)),
    y: Math.min(vh - ey, Math.max(ey - h * v.k, v.y)),
  }
}

// Zoom to k keeping the plane point under (px, py) of the view in place.
// Below minZoom after a fit, zooming out stops where it is.
export function zoomAround(v: View, k: number, px: number, py: number): View {
  const next = clampZoom(k, Math.min(minZoom, v.k))
  const r = next / v.k
  return { k: next, x: px - (px - v.x) * r, y: py - (py - v.y) * r }
}

// Moves labels down so that no two of one group come closer than gap;
// groups are the labels of the edges leaving one service, which would
// otherwise sit on each other where the edges fan out.
export function spreadLabels<T extends { group: string; ly: number }>(labels: T[], gap: number): void {
  const groups = new Map<string, T[]>()
  for (const l of labels) {
    const g = groups.get(l.group) ?? []
    g.push(l)
    groups.set(l.group, g)
  }
  for (const g of groups.values()) {
    g.sort((a, b) => a.ly - b.ly)
    for (let i = 1; i < g.length; i++) g[i].ly = Math.max(g[i].ly, g[i - 1].ly + gap)
  }
}

class DependencyGraphView {
  // The project whose graph is open; null when closed.
  project: Project | null = $state.raw(null)

  open(p: Project) {
    this.project = p
  }

  close() {
    this.project = null
  }
}

export const dependencyGraph = new DependencyGraphView()
