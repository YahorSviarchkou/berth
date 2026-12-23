import type { Container, Port } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import { compactAgo, compactSeconds, compactSince, toDate } from './format'

export type Tone = 'running' | 'busy' | 'stopped' | 'failed'

// Running as Go and the tray count it: paused and restarting containers are not.
export function isRunning(state: string): boolean {
  return state === 'running'
}

// Stopped for good, so it can be removed without force.
export function isStopped(state: string): boolean {
  return state === 'exited' || state === 'created' || state === 'dead'
}

export type Health = 'healthy' | 'unhealthy' | 'starting' | null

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

// 128 + SIGINT, SIGKILL and SIGTERM: an ordinary docker stop ends this way,
// so these codes alone do not say that the container failed. The
// notifications go by the same codes: failed in internal/notices/watch.go,
// to be changed together with this.
const stopCodes: Partial<Record<number, string>> = {
  130: 'Stopped by an interrupt (Ctrl+C)',
  137: 'Stopped by force, or out of memory',
  143: 'Stopped on request (SIGTERM)',
}

// What is wrong with a container, if anything.
export type Issue = 'failed' | 'unhealthy' | null

export function issueOf(state: string, exitCode: number | null, health: Health): Issue {
  if (state === 'dead') return 'failed'
  if (state === 'exited' && exitCode && !(exitCode in stopCodes)) return 'failed'
  if (state === 'running' && health === 'unhealthy') return 'unhealthy'
  return null
}

// The same for a container of the list, from Docker's status text.
export function listIssue(c: Container): Issue {
  return issueOf(c.state, exitCodeOf(c.status), healthOf(c.status))
}

export type IssueCounts = { failed: number; unhealthy: number }

export function countIssues(containers: Container[]): IssueCounts {
  const n: IssueCounts = { failed: 0, unhealthy: 0 }
  for (const c of containers) {
    const issue = listIssue(c)
    if (issue) n[issue]++
  }
  return n
}

export function stateTone(state: string, issue: Issue): Tone {
  if (issue === 'failed') return 'failed'
  if (issue === 'unhealthy') return 'busy'
  if (state === 'running') return 'running'
  if (isStopped(state)) return 'stopped'
  return 'busy'
}

// A short sentence for the tooltip; empty when the status text says it all.
export function statusNote(state: string, exitCode: number | null, issue: Issue): string {
  if (issue === 'unhealthy') return 'Its health check fails'
  if (state === 'dead') return 'Docker could not remove it completely'
  if (state !== 'exited' || !exitCode) return ''
  return stopCodes[exitCode] ?? 'It ended with an error'
}

const unitSeconds: Record<string, number> = {
  second: 1,
  minute: 60,
  hour: 3600,
  day: 86400,
  week: 7 * 86400,
  month: 30 * 86400,
  year: 365 * 86400,
}

// Reads Docker's wording of a duration, "2 hours" or "About a minute", as
// precise as it is; null when the text is something else.
function durationSeconds(text: string): number | null {
  const body = text.toLowerCase()
  if (body === 'less than a second') return 0
  if (body === 'about a minute') return 60
  if (body === 'about an hour') return 3600
  const n = /^(\d+)\s+([a-z]+?)s?$/.exec(body)
  if (!n || !(n[2] in unitSeconds)) return null
  // Docker rounds hours to the nearest one; take the lower bound so the list
  // agrees with the details screen, which rounds down.
  const round = n[2] === 'hour' ? 1800 : 0
  return Number(n[1]) * unitSeconds[n[2]] - round
}

// The uptime in "Up 2 hours (healthy)".
function upSeconds(status: string): number | null {
  const m = /^Up\s+(.*?)(\s+\(.*\))?$/.exec(status)
  return m ? durationSeconds(m[1]) : null
}

// The time since the exit in "Exited (0) 2 hours ago", in the words of the
// details screen.
function exitedAgo(status: string, elapsed: number): string {
  const m = /\)\s+(.+)$/.exec(status)
  if (!m) return ''
  const s = durationSeconds(m[1].replace(/\s+ago$/, ''))
  return s === null ? m[1] : compactAgo(s + elapsed)
}

// The list's status text. The list holds Docker's status text from its last
// load, so an uptime or the time since an exit adds `elapsed`, the seconds
// since that load. An exit code shows unless it is 0.
export function listStatus(state: string, status: string, elapsed = 0): string {
  switch (state) {
    case 'running': {
      const up = upSeconds(status)
      return up === null ? 'Running' : `Running · ${compactSeconds(up + Math.max(0, elapsed))}`
    }
    case 'restarting':
      return 'Restarting…'
    case 'paused':
      return 'Paused'
    case 'exited': {
      const code = exitCodeOf(status)
      const ago = exitedAgo(status, Math.max(0, elapsed))
      return `Exited${code ? ` (${code})` : ''}${ago ? ` · ${ago}` : ''}`
    }
    case 'created':
      return 'Created'
    case 'removing':
      return 'Removing…'
    case 'dead':
      return 'Dead'
    default:
      return status || state
  }
}

// The tooltip of the list's status; `text` is what listStatus gave.
export function listStatusTitle(c: Container, text: string): string {
  const issue = listIssue(c)
  const note = statusNote(c.state, exitCodeOf(c.status), issue)
  if (issue === 'unhealthy') return `${text} · unhealthy. ${note}.`
  // The age in Docker's own text would stay as old as the last load.
  if (isStopped(c.state)) return note ? `${text}. ${note}.` : text
  return c.status
}

export function detailStatus(
  state: string,
  startedAt: string,
  finishedAt: string,
  exitCode: number,
  now = Date.now(),
): string {
  switch (state) {
    case 'running': {
      const up = compactSince(startedAt, now)
      return up ? `Running · ${up}` : 'Running'
    }
    case 'exited': {
      const at = toDate(finishedAt)
      return `Exited (${exitCode})${at ? ` · ${compactAgo((now - at.getTime()) / 1000)}` : ''}`
    }
    default:
      return listStatus(state, '')
  }
}

type Labels = Container['labels']

const projectLabel = 'com.docker.compose.project'
const oneoffLabel = 'com.docker.compose.oneoff'
const hookLabel = 'com.docker.compose.hook'

// The compose project a container belongs to, or ''; the same rule as in Go
// (internal/docker). Compose puts the project and service labels on the
// images it builds too, and a docker run container inherits them; the
// oneoff or hook label is only on containers compose created.
export function composeProject(labels: Labels): string {
  if (labels?.[oneoffLabel] === undefined && labels?.[hookLabel] === undefined) return ''
  return labels[projectLabel] ?? ''
}

// The service a container is a replica of, or ''. The containers of
// `compose run` and of hooks belong to the project, but stand for no service.
export function composeService(labels: Labels): string {
  if (!composeProject(labels) || labels?.[oneoffLabel] === 'True' || labels?.[hookLabel] !== undefined) return ''
  return labels?.['com.docker.compose.service'] ?? ''
}

export type PublishedPort = { text: string; publicPort: number; tcp: boolean }

// Docker lists a published port once per address family; show it once.
export function publishedPorts(ports: Port[] | null): PublishedPort[] {
  const seen = new Set<string>()
  const out: PublishedPort[] = []
  for (const p of ports ?? []) {
    if (!p.publicPort) continue
    const tcp = !p.type || p.type === 'tcp'
    const text = `${p.publicPort}:${p.privatePort}${tcp ? '' : `/${p.type}`}`
    if (!seen.has(text)) {
      seen.add(text)
      out.push({ text, publicPort: p.publicPort, tcp })
    }
  }
  return out
}
