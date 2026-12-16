import type { GraphEdge, Project } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Container } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'

// Conditions as compose names them; mirrors the constants in internal/compose.
export const conditionStarted = 'service_started'
export const conditionHealthy = 'service_healthy'
export const conditionCompleted = 'service_completed_successfully'

export type Health = 'healthy' | 'unhealthy' | 'starting' | null

// What a service shows in the graph, from its container in the live list.
export type Phase =
  | 'none' // no container
  | 'created' // created, not started: compose may be waiting for its dependencies
  | 'restarting'
  | 'health' // running, health check not passed yet
  | 'running' // running, no health check
  | 'healthy'
  | 'unhealthy'
  | 'completed' // a one-shot dependency that exited 0
  | 'exited' // exited 0, or paused, removing: not a failure
  | 'failed' // exited with a code other than 0, or dead

export type Live = {
  container: Container | null
  // Containers of the service, more than one when it is scaled.
  count: number
  phase: Phase
  health: Health
  exitCode: number | null
}

// Docker puts health in the status text: "Up 5 seconds (health: starting)".
// The list has no other field for it on every Engine version Berth supports.
export function healthOf(status: string): Health {
  const m = /\((healthy|unhealthy|health: starting)\)/.exec(status)
  if (!m) return null
  return m[1] === 'health: starting' ? 'starting' : (m[1] as Health)
}

// "Exited (137) 5 minutes ago" → 137.
export function exitCodeOf(status: string): number | null {
  const m = /^Exited \((-?\d+)\)/.exec(status)
  return m ? Number(m[1]) : null
}

// oneShot says other services wait for this one to complete.
export function phaseOf(c: Container | null, oneShot: boolean): Phase {
  if (!c) return 'none'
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
      if (code !== null && code !== 0) return 'failed'
      return oneShot ? 'completed' : 'exited'
    }
    case 'dead':
      return 'failed'
    default:
      return 'exited'
  }
}

export function phaseText(l: Live): string {
  switch (l.phase) {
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
      return l.exitCode !== null ? `exited (${l.exitCode})` : (l.container?.state ?? 'failed')
    case 'exited':
      return l.container?.state === 'exited' ? `exited (${l.exitCode ?? 0})` : (l.container?.state ?? '')
  }
}

// The project's containers by service, one-off `compose run` containers
// left out; replicas in name order.
export function containersByService(project: string, containers: Container[]): Map<string, Container[]> {
  const out = new Map<string, Container[]>()
  for (const c of containers) {
    const labels = c.labels ?? {}
    if (labels['com.docker.compose.project'] !== project) continue
    if (labels['com.docker.compose.oneoff'] === 'True') continue
    const svc = labels['com.docker.compose.service']
    if (!svc) continue
    const list = out.get(svc) ?? []
    list.push(c)
    out.set(svc, list)
  }
  for (const list of out.values()) list.sort((a, b) => a.name.localeCompare(b.name))
  return out
}

export function liveOf(list: Container[] | undefined, oneShot: boolean): Live {
  const c = list?.[0] ?? null
  return {
    container: c,
    count: list?.length ?? 0,
    phase: phaseOf(c, oneShot),
    health: c ? healthOf(c.status) : null,
    exitCode: c ? exitCodeOf(c.status) : null,
  }
}

// met: the dependency has reached the condition. waiting: the dependent
// sits created while compose waits for it. failed: it waits for something
// that will not come. idle: nothing is going on.
export type EdgeState = 'met' | 'waiting' | 'failed' | 'idle'

export function conditionMet(condition: string, dep: Live): boolean {
  switch (condition) {
    case conditionHealthy:
      return dep.phase === 'healthy'
    case conditionCompleted:
      return dep.phase === 'completed' || (dep.phase === 'exited' && dep.exitCode === 0)
    default:
      // Started once is enough, even if it has exited since.
      return dep.phase !== 'none' && dep.phase !== 'created'
  }
}

export function edgeState(e: GraphEdge, from: Live, to: Live): EdgeState {
  if (conditionMet(e.condition, from)) return 'met'
  if (to.phase !== 'created') return 'idle'
  const hopeless =
    from.phase === 'failed' ||
    (e.condition === conditionHealthy && from.phase === 'unhealthy') ||
    (e.condition !== conditionStarted && from.phase === 'exited')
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
