import { Events } from '@wailsio/runtime'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { ImageView } from '../../bindings/github.com/YahorSviarchkou/berth'
import { DockerChanged, DockerState, StatsList, StreamError } from '../../bindings/events'
import type { Group } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Container, Engine, Volume } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import type { Change } from '../../bindings/github.com/YahorSviarchkou/berth/internal/events'
import type { Sample } from '../../bindings/github.com/YahorSviarchkou/berth/internal/stats'
import { isStopped } from './containers'
import { errorText, toasts } from './ui.svelte'

// Emitted by Go when the window is shown (true) or hidden to the tray (false).
const AppVisibility = 'app:visibility'

export type Connection = 'connecting' | 'connected' | 'down'

// Runs fn at most once at a time; calls made meanwhile collapse into one rerun.
function serial(fn: () => Promise<void>): () => Promise<void> {
  let running: Promise<void> | null = null
  let again = false
  return () => {
    if (running) {
      again = true
      return running
    }
    running = (async () => {
      do {
        again = false
        await fn()
      } while (again)
    })().finally(() => {
      running = null
    })
    return running
  }
}

class List<T> {
  items: T[] = $state.raw([])
  loaded = $state(false)
  loading = $state(false)
  error = $state('')
  readonly load: () => Promise<void>

  constructor(fetch: () => Promise<T[] | null>) {
    this.load = serial(async () => {
      this.loading = true
      try {
        this.items = (await fetch()) ?? []
        this.error = ''
        this.loaded = true
      } catch (err) {
        this.error = errorText(err)
      } finally {
        this.loading = false
      }
    })
  }
}

// Volume sizes by name, measured by a separate slow call (system df).
class VolumeSizes {
  byName: Partial<Record<string, number>> = $state.raw({})
  loading = $state(false)
  // A load finished; known says it succeeded, so the sizes can be summed.
  settled = $state(false)
  known = $state(false)
  readonly load = serial(async () => {
    this.loading = true
    try {
      this.byName = (await App.VolumeSizes()) ?? {}
      this.known = true
    } catch {
      // The sizes show as unknown; the list itself still works.
      this.byName = {}
      this.known = false
    } finally {
      this.loading = false
      this.settled = true
    }
  })

  // Bytes, or -1 when unknown.
  of(name: string): number {
    return this.byName[name] ?? -1
  }

  get pending(): boolean {
    return this.loading || !this.settled
  }
}

class Docker {
  connection: Connection = $state('connecting')
  engine: Engine | null = $state.raw(null)
  downError = $state('')

  groups = new List<Group>(() => App.Containers())
  images = new List<ImageView>(() => App.Images())
  volumes = new List<Volume>(() => App.Volumes())
  volumeSizes = new VolumeSizes()

  listStats: Record<string, Sample> = $state.raw({})

  containers: Container[] = $derived(this.groups.items.flatMap((g) => g.containers ?? []))
  runningCount = $derived(this.containers.filter((c) => !isStopped(c.state)).length)
  stoppedCount = $derived(this.containers.length - this.runningCount)

  private changeHandlers = new Set<(c: Change) => void>()
  private resumeHandlers = new Set<() => void>()
  private started = false

  start() {
    if (this.started) return
    this.started = true

    Events.On(DockerState, (ev) => {
      const s = ev.data
      if (s.connected) {
        if (this.connection === 'down') void this.connect()
      } else {
        this.connection = 'down'
        this.downError = s.error || 'Lost the connection to Docker'
      }
    })

    Events.On(DockerChanged, (ev) => {
      const c = ev.data
      if (this.connection !== 'connected') return
      if (c.containers || c.resync) void this.loadContainers()
      for (const h of this.changeHandlers) h(c)
    })

    Events.On(StatsList, (ev) => {
      const next = { ...this.listStats }
      for (const s of ev.data ?? []) next[s.id] = s
      this.listStats = next
    })

    // The screen that owns the stream marks its own view; the toast says why.
    Events.On(StreamError, (ev) => {
      const e = ev.data
      const what = e.kind === 'logs' ? 'Log stream' : 'Stats stream'
      toasts.show(`${what} stopped: ${e.error}`, 'error')
    })

    Events.On(AppVisibility, (ev) => {
      if (ev.data !== true || this.connection !== 'connected') return
      void this.loadContainers()
      for (const h of this.resumeHandlers) h()
    })

    void this.connect()
  }

  async connect() {
    try {
      this.engine = await App.Engine()
      this.downError = ''
      this.connection = 'connected'
      await this.loadContainers()
    } catch (err) {
      this.connection = 'down'
      this.downError = errorText(err)
    }
  }

  async loadContainers() {
    await this.groups.load()
    // Drop samples of containers that stopped or went away.
    const running = new Set(this.containers.filter((c) => !isStopped(c.state)).map((c) => c.id))
    const kept: Record<string, Sample> = {}
    for (const [id, s] of Object.entries(this.listStats)) if (running.has(id)) kept[id] = s
    this.listStats = kept
  }

  containerByName(name: string): Container | undefined {
    return this.containers.find((c) => c.name === name)
  }

  // Lets the visible screen refetch its data on docker:changed.
  onChange(fn: (c: Change) => void): () => void {
    this.changeHandlers.add(fn)
    return () => this.changeHandlers.delete(fn)
  }

  // Lets the visible screen restart its streams when the window is shown
  // again; Go stopped them when it was hidden.
  onResume(fn: () => void): () => void {
    this.resumeHandlers.add(fn)
    return () => this.resumeHandlers.delete(fn)
  }
}

export const docker = new Docker()
