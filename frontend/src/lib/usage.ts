import type { Sample } from '../../bindings/github.com/YahorSviarchkou/berth/internal/stats'
import { formatBytes } from './format'

// Percent of one core; the decimal only matters while the number is small.
function cpuPercent(n: number): string {
  if (!Number.isFinite(n)) return '—'
  const tenths = Math.round(n * 10) / 10
  return `${tenths < 10 ? tenths : Math.round(n)}%`
}

// The most a container or the machine can use: "/ 1600%", empty while unknown.
export function cpuMaxText(max: number): string {
  return max > 0 ? `/ ${cpuPercent(max)}` : ''
}

export function cpuText(percent: number, max: number): string {
  return `${cpuPercent(percent)} ${cpuMaxText(max)}`.trim()
}

export function coresText(n: number): string {
  const digits = n < 1 ? 100 : 10
  return String(Math.round(n * digits) / digits)
}

// Go decides what is near (cpuNear, memNear); these say it in words.
function near(is: boolean, text: string): string {
  return is ? `Near its limit: ${text}` : text
}

export function cpuTitle(s: Sample): string {
  if (s.cpuMax <= 0) return ''
  const max = s.cpuMax / 100
  return near(s.cpuNear, `${coresText(s.cpuPercent / 100)} of ${coresText(max)} ${max === 1 ? 'core' : 'cores'}`)
}

export function memTitle(s: Sample): string {
  if (s.memLimit <= 0) return ''
  const [used, unit] = formatBytes(s.memUsage).split(' ')
  const limit = formatBytes(s.memLimit)
  return near(s.memNear, `${limit.endsWith(` ${unit}`) ? used : `${used} ${unit}`} of ${limit}`)
}

export type Total = { cpu: number; cpuMax: number; mem: number }

// Sums samples of several containers. The maximum is the whole machine, not
// the sum of the containers' own limits, which overlap.
export function totalUsage(samples: Sample[]): Total {
  const total: Total = { cpu: 0, cpuMax: 0, mem: 0 }
  for (const s of samples) {
    total.cpu += s.cpuPercent
    total.mem += s.memUsage
    total.cpuMax = Math.max(total.cpuMax, s.onlineCpus * 100)
  }
  return total
}
