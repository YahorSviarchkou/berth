import { CancelError, Events } from '@wailsio/runtime'
import type { CancellablePromise } from '@wailsio/runtime'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { ImageView } from '../../bindings/github.com/YahorSviarchkou/berth'
import { DockerChanged, DockerState, StatsList, StreamError } from '../../bindings/events'
import type { Group } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Container, Engine, Volume } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import type { Change } from '../../bindings/github.com/YahorSviarchkou/berth/internal/events'
import type { Sample } from '../../bindings/github.com/YahorSviarchkou/berth/internal/stats'
import { isRunning } from './containers'
import { errorText, toasts } from './ui.svelte'

// Emitted by Go when the window is shown (true) or hidden to the tray (false).
const AppVisibility = 'app:visibility'

export type Connection = 'connecting' | 'connected' | 'down'

// Runs fn at most once at a time; calls made meanwhile collapse into one rerun.
export function serial(fn: () => Promise<void>): () => Promise<void> {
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
  // When items last arrived, in ms.
  loadedAt = $state(0)
  loaded = $state(false)
  loading = $state(false)
  error = $state('')
  readonly load: () => Promise<void>

  constructor(fetch: () => Promise<T[] | null>) {
    this.load = serial(async () => {
      this.loading = true
      try {
        this.items = (await fetch()) ?? []
        this.loadedAt = Date.now()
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

// Volume sizes by name, measured by a separate slow call (system df) only
// while the Volumes screen is open and the window is shown.
class VolumeSizes {
  byName: Partial<Record<string, number>> = $state.raw({})
  loading = $state(false)
  // A load finished; known says it succeeded, so the sizes can be summed.
  settled = $state(false)
  known = $state(false)
  private open = false
  private call: CancellablePromise<unknown> | null = null

  constructor(private visible: () => boolean) {}

  readonly load = serial(async () => {
    // The resync after the window is shown again measures again.
    if (!this.open || !this.visible()) return
    this.loading = true
    const call = App.VolumeSizes()
    this.call = call
    try {
      this.byName = (await call) ?? {}
      this.known = true
      this.settled = true
    } catch (err) {
      // Cancelled because the screen closed: keep what was known.
      if (err instanceof CancelError) return
      // The sizes show as unknown; the list itself still works.
      this.byName = {}
      this.known = false
      this.settled = true
    } finally {
      this.call = null
      this.loading = false
    }
  })

  // The Volumes screen opens and closes the measuring; closing cancels a
  // running system df.
  setOpen(open: boolean) {
    this.open = open
    if (!open) void this.call?.cancel()
  }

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
  // The window is shown; Go stops every stream while it is hidden.
  visible = $state(true)
  volumeSizes = new VolumeSizes(() => this.visible)

  listStats: Record<string, Sample> = $state.raw({})
  // When the last round of list stats arrived, empty while nothing runs: the
  // list's uptimes and exit ages count on from its load to here, with no
  // timer of their own.
  listStatsAt = $state(0)

  containers: Container[] = $derived(this.groups.items.flatMap((g) => g.containers ?? []))
  runningCount = $derived(this.containers.filter((c) => isRunning(c.state)).length)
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
      this.listStats = this.runningOnly(next)
      this.listStatsAt = Date.now()
    })

    // The screen that owns the stream marks its own view; the toast says why.
    Events.On(StreamError, (ev) => {
      const e = ev.data
      const what = e.kind === 'logs' ? 'Log stream' : 'Stats stream'
      toasts.show(`${what} stopped: ${e.error}`, 'error')
    })

    // Data reloads come with the resync docker:changed that Go sends after
    // showing the window; resume handlers only restart streams.
    Events.On(AppVisibility, (ev) => {
      this.visible = ev.data === true
      if (!this.visible || this.connection !== 'connected') return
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
    this.listStats = this.runningOnly(this.listStats)
  }

  // Drops samples of containers that stopped or went away; a round that was
  // under way when one stopped can still bring its sample.
  private runningOnly(samples: Record<string, Sample>): Record<string, Sample> {
    const running = new Set(this.containers.filter((c) => isRunning(c.state)).map((c) => c.id))
    const kept: Record<string, Sample> = {}
    for (const [id, s] of Object.entries(samples)) if (running.has(id)) kept[id] = s
    return kept
  }

  // Seconds from the last containers load to the last stats round.
  get sinceLoad(): number {
    return Math.max(0, (this.listStatsAt - this.groups.loadedAt) / 1000)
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
