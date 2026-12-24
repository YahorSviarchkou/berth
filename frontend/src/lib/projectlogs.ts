import type { Source } from '../../bindings/github.com/YahorSviarchkou/berth/internal/logs'

// A line of the services list in the merged logs of a project: a replica of
// a service, or one container of `docker compose run`. A recreated container
// takes the place of the old one, so key, colour and filter stay.
export type LogSource = {
  key: string
  service: string
  replica: number
  // api-1, or api while the service has one replica.
  label: string
  // The containers behind it, by Source.index; the last one is current.
  containers: Source[]
}

export type LogService = { name: string; sources: LogSource[] }

export function sourceKey(s: Source): string {
  return s.replica > 0 ? `${s.service}-${s.replica}` : s.name
}

// Groups the containers of the project by service, in name order, with the
// replicas by number and the containers of `compose run` last.
export function groupSources(project: string, containers: Source[]): LogService[] {
  const services = new Map<string, Map<string, LogSource>>()
  for (const c of containers) {
    const name = c.service || c.name
    let sources = services.get(name)
    if (!sources) services.set(name, (sources = new Map()))
    const key = sourceKey(c)
    const have = sources.get(key)
    if (have) have.containers.push(c)
    else sources.set(key, { key, service: name, replica: c.replica, label: '', containers: [c] })
  }
  const out = [...services].map(([name, sources]) => ({ name, sources: [...sources.values()] }))
  out.sort((a, b) => a.name.localeCompare(b.name))
  for (const s of out) {
    s.sources.sort((a, b) => (a.replica || Infinity) - (b.replica || Infinity) || a.key.localeCompare(b.key))
    const replicas = s.sources.filter((x) => x.replica > 0).length
    for (const x of s.sources) {
      if (x.replica > 0) x.label = replicas > 1 ? `${s.name}-${x.replica}` : s.name
      else x.label = x.key.startsWith(`${project}-`) ? x.key.slice(project.length + 1) : x.key
    }
  }
  return out
}

// Colours of the service names: at least 8.9:1 on --bg-code and 7.9:1 on
// --bg-row-hover, and none of them the amber of WARN or the red of ERROR.
const palette = [
  '#98bffe',
  '#86d489',
  '#e3a2f2',
  '#28d6df',
  '#bbc75f',
  '#fc9ac9',
  '#54d8b1',
  '#b9affc',
  '#59ccfe',
  '#d0ab90',
]

function hash(text: string): number {
  let h = 0
  for (let i = 0; i < text.length; i++) h = (h * 31 + text.charCodeAt(i)) >>> 0
  return h
}

// Colours by service name. A name asks for the same colour every time and
// gets the next free one when another service has it, so two services share
// a colour only once all are taken. The name always stands beside it.
export class ServiceColors {
  private given = new Map<string, string>()

  // In name order, so that the same services get the same colours again.
  assign(names: string[]) {
    for (const name of [...names].sort()) {
      if (this.given.has(name)) continue
      const start = hash(name) % palette.length
      const used = [...this.given.values()]
      const free = palette.map((_, i) => palette[(start + i) % palette.length]).find((c) => !used.includes(c))
      this.given.set(name, free ?? palette[start])
    }
  }

  of(name: string): string {
    return this.given.get(name) ?? palette[0]
  }
}
