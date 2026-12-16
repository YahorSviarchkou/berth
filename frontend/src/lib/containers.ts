import type { Port } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import { compactSeconds, compactSince, relativeTime } from './format'

export type Tone = 'running' | 'busy' | 'stopped'

// Running as Go and the tray count it: paused and restarting containers are not.
export function isRunning(state: string): boolean {
  return state === 'running'
}

// Stopped for good, so it can be removed without force.
export function isStopped(state: string): boolean {
  return state === 'exited' || state === 'created' || state === 'dead'
}

export function stateTone(state: string): Tone {
  if (state === 'running') return 'running'
  if (isStopped(state)) return 'stopped'
  return 'busy'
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

// Reads the uptime from the "Up 2 hours (healthy)" text of the containers
// list, as precise as Docker's wording; null when the text says no uptime.
export function upSeconds(status: string): number | null {
  const m = /^Up\s+(.*?)(\s+\(.*\))?$/.exec(status)
  if (!m) return null
  const body = m[1].toLowerCase()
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

// The list's status text. The list holds Docker's status text from its last
// load, so a running container's uptime adds `elapsed`, the seconds since
// that load.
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
      const ago = /\)\s+(.+)$/.exec(status)
      return ago ? `Exited · ${ago[1]}` : 'Exited'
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
      const ago = relativeTime(finishedAt, now)
      return `Exited (${exitCode})${ago === '—' ? '' : ` · ${ago}`}`
    }
    default:
      return listStatus(state, '')
  }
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
