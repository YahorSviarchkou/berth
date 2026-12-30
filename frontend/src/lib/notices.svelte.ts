import { Events } from '@wailsio/runtime'
import { NoticesChanged, NoticesOpen } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import { Kind, type Notice, type State } from '../../bindings/github.com/YahorSviarchkou/berth/internal/notices'
import type { Tone } from './containers'
import { docker } from './docker.svelte'
import { projects } from './projects.svelte'
import { href, router } from './router.svelte'
import { panelSize } from './runpanel.svelte'
import { scenarios } from './scenarios.svelte'
import { attempt, layout, toasts } from './ui.svelte'
import { winter } from './winter.svelte'

// Dot and text colour as the lists mark a failed and an unhealthy container
// (stateTone in containers.ts).
export function noticeTone(n: Notice): Tone {
  if (n.kind === Kind.KindUnhealthy) return 'busy'
  return n.problem ? 'failed' : 'running'
}

// Where an entry leads; null when nothing of it is left.
type Target = { to: 'run' | 'container' | 'group' | 'projects' | 'file' } | null

// The entries live in Go, so they outlast the window and a reload; this is
// the page's copy, and what opens them.
class Notices {
  items: Notice[] = $state.raw([])
  unread = $state(0)
  // Something is new that is no problem.
  news = $state(false)
  desktop = $state(false)
  desktopSupported = $state(false)
  panel = $state(false)
  // The ages count to the last change or opening, with no timer.
  now = $state(Date.now())
  // The last entry that came without a toast, for screen readers.
  announced: Notice | null = $state.raw(null)

  private rev = -1
  private started = false

  start() {
    if (this.started) return
    this.started = true
    Events.On(NoticesChanged, (ev) => {
      const { state, added, toast } = ev.data
      this.apply(state)
      const n = added ? this.items.find((i) => i.id === added) : undefined
      if (n) this.tell(n, toast)
      if (this.panel && (state.unread > 0 || state.news)) void this.seen()
      if (n?.kind === Kind.KindRun && !n.problem) winter.celebrate()
    })
    Events.On(NoticesOpen, (ev) => {
      const n = this.items.find((i) => i.id === ev.data)
      // Nothing left to lead to: the entry says so.
      if (n && !this.open(n)) this.openPanel()
    })
    // Hidden, the panel would mark what comes as seen.
    $effect.root(() => {
      $effect(() => {
        if (!docker.visible) this.panel = false
      })
    })
    void this.load()
  }

  private async load() {
    try {
      this.apply(await App.Notices())
    } catch (err) {
      toasts.error(err)
    }
  }

  private apply(s: State) {
    // An answer that a later push has overtaken.
    if (s.rev < this.rev) return
    this.rev = s.rev
    this.items = s.items ?? []
    this.unread = s.unread
    this.news = s.news
    this.desktop = s.desktop
    this.desktopSupported = s.desktopSupported
    this.now = Date.now()
  }

  private tell(n: Notice, toast: boolean) {
    if (!toast || (n.runId && scenarios.onScreen(n.runId))) {
      this.announced = n
      return
    }
    // The run's error can quote its output, so it stays inside the window.
    const error = scenarios.runs[n.runId]?.error
    const kind = n.kind === Kind.KindUnhealthy ? 'warn' : n.problem ? 'error' : 'info'
    toasts.show(error ? `${n.text}: ${error}` : n.text, kind, true)
  }

  openPanel() {
    this.panel = true
    this.now = Date.now()
    void this.seen()
  }

  private async seen() {
    try {
      this.apply(await App.NoticesSeen())
    } catch (err) {
      toasts.error(err)
    }
  }

  async clear() {
    try {
      this.apply(await App.ClearNotices())
    } catch (err) {
      toasts.error(err)
    }
  }

  async setDesktop(on: boolean) {
    // On an error the switch still holds until Berth quits.
    await attempt(() => App.SetDesktopNotices(on))
    await this.load()
  }

  private target(n: Notice): Target {
    // Whether the file is still there shows on the click.
    if (n.kind === Kind.KindExport) return { to: 'file' }
    if (n.runId && scenarios.has(n.runId)) return { to: 'run' }
    const known = docker.connection === 'connected' && docker.groups.loaded
    if (n.containerId) {
      return !known || docker.containers.some((c) => c.id === n.containerId) ? { to: 'container' } : null
    }
    if (docker.groups.items.some((g) => !g.standalone && g.project.name === n.project)) return { to: 'group' }
    if (!n.runId) return known ? null : { to: 'group' }
    const listed =
      !projects.loaded ||
      !scenarios.loaded ||
      projects.apps.some((a) => a.name === n.project) ||
      scenarios.of(n.project).length > 0
    return listed ? { to: 'projects' } : null
  }

  // What the entry is about does not exist any more.
  gone(n: Notice): boolean {
    return this.target(n) === null
  }

  // Leads to what the entry is about; false when that is gone.
  open(n: Notice): boolean {
    const target = this.target(n)
    if (!target) return false
    this.panel = false
    if (target.to === 'file') {
      void attempt(() => App.ShowFile(n.path))
      return true
    }
    layout.logsFullScreen = false
    if (target.to === 'run') {
      scenarios.show(n.runId)
      return true
    }
    // The run panel may cover the screen it leads to, even the current one.
    if (scenarios.shown && !scenarios.panelCollapsed && panelSize.fills) panelSize.restore()
    if (target.to === 'container') router.go(href.container(n.containerId, 'logs'))
    else if (target.to === 'group') projects.showInContainers(n.project)
    else router.go(href.projects)
    return true
  }
}

export const notices = new Notices()
