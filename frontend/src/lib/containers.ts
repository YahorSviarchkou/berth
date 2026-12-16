import type { Port } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import { compactSince, relativeTime } from './format'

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

const upUnits: Record<string, string> = {
  second: 's',
  seconds: 's',
  minute: 'm',
  minutes: 'm',
  hour: 'h',
  hours: 'h',
  day: 'd',
  days: 'd',
  week: 'w',
  weeks: 'w',
  month: 'mo',
  months: 'mo',
  year: 'y',
  years: 'y',
}

// Turns the "Up 2 hours (healthy)" text of the containers list into "2h".
function compactUp(status: string): string {
  const m = /^Up\s+(.*?)(\s+\(.*\))?$/.exec(status)
  if (!m) return ''
  const body = m[1]
  if (/^less than a second$/i.test(body)) return '0s'
  if (/^about an? hour$/i.test(body)) return '1h'
  if (/^about a minute$/i.test(body)) return '1m'
  const n = /^(\d+)\s+(\w+)$/.exec(body)
  if (n && upUnits[n[2].toLowerCase()]) return `${n[1]}${upUnits[n[2].toLowerCase()]}`
  return body
}

export function listStatus(state: string, status: string): string {
  switch (state) {
    case 'running': {
      const up = compactUp(status)
      return up ? `Running · ${up}` : 'Running'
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

export function detailStatus(state: string, startedAt: string, finishedAt: string, exitCode: number): string {
  switch (state) {
    case 'running': {
      const up = compactSince(startedAt)
      return up ? `Running · ${up}` : 'Running'
    }
    case 'exited': {
      const ago = relativeTime(finishedAt)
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
