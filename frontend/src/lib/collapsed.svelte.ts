import { SvelteSet } from 'svelte/reactivity'

function load(storageKey: string): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(storageKey) ?? '[]')
    return Array.isArray(v) ? v.filter((k): k is string => typeof k === 'string') : []
  } catch {
    return []
  }
}

// The groups the user folded in some way, by group key, kept in localStorage
// so they stay so after a restart.
// TODO(linux): check that localStorage survives a restart in WebKitGTK, where
// the page is served from the wails:// scheme.
class Collapsed {
  private keys: SvelteSet<string>

  constructor(private storageKey: string) {
    this.keys = new SvelteSet<string>(load(storageKey))
  }

  has(key: string): boolean {
    return this.keys.has(key)
  }

  // Saving drops the keys of groups that are not in `present`, so projects
  // that are gone do not pile up.
  set(keys: string[], on: boolean, present: string[]) {
    for (const k of keys) {
      if (on) this.keys.add(k)
      else this.keys.delete(k)
    }
    const seen = new Set(present)
    for (const k of [...this.keys]) if (!seen.has(k)) this.keys.delete(k)
    try {
      localStorage.setItem(this.storageKey, JSON.stringify([...this.keys]))
    } catch {
      // Storage full or unavailable: the state still holds until a restart.
    }
  }
}

// The project groups of the Containers screen.
export const collapsed = new Collapsed('berth.collapsedGroups')
// The compose groups of the Containers screen whose stopped containers fold
// into one row.
export const hiddenStopped = new Collapsed('berth.hiddenStoppedGroups')
// The folder groups of the Projects screen's folder view, by path.
export const collapsedFolders = new Collapsed('berth.collapsedFolders')
