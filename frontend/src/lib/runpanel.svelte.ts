import { innerHeight } from 'svelte/reactivity/window'

const storageKey = 'berth.runPanelHeight'

export const minPanelHeight = 120

function load(): number | null {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(storageKey) ?? 'null')
    return typeof v === 'number' && Number.isFinite(v) ? v : null
  } catch {
    return null
  }
}

// The height of the run panel. Only the height the user set is kept in
// localStorage; it is clamped to the window when used, so a small window
// does not change it. Taking the whole room is the expanded state, which
// lasts until the panel closes or shows another run.
class RunPanelSize {
  // The height the user set, or null for the default.
  height: number | null = $state(load())
  expanded = $state(false)
  // What the screen and the panel share, between the navigation and the
  // status bar; 0 until it is measured.
  room = $state(0)

  private get wanted(): number {
    return this.height ?? Math.min(240, Math.round((innerHeight.current ?? 0) * 0.35))
  }

  // Nothing of the screen is left in view: expanded, or a height set in a
  // larger window.
  get fills(): boolean {
    return this.expanded || (this.room > 0 && this.wanted >= this.room)
  }

  get current(): number {
    if (this.fills && this.room > 0) return this.room
    return Math.max(minPanelHeight, this.wanted)
  }

  // Sets the height; one that takes the whole room expands the panel, and
  // `before` is then the height to go back to.
  resize(to: number, before: number | null) {
    this.expanded = to >= this.room
    this.height = this.expanded ? before : Math.max(minPanelHeight, Math.round(to))
  }

  save() {
    if (this.height === null) return
    try {
      localStorage.setItem(storageKey, JSON.stringify(this.height))
    } catch {
      // Storage full or unavailable: the height still holds until a restart.
    }
  }

  expand() {
    this.expanded = true
  }

  restore() {
    this.expanded = false
    // The height itself fills this window: the default brings the screen
    // back, and the saved height stays for a larger window.
    if (this.fills) this.height = null
  }

  toggle() {
    if (this.fills) this.restore()
    else this.expand()
  }
}

export const panelSize = new RunPanelSize()
