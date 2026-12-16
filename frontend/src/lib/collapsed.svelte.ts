import { SvelteSet } from 'svelte/reactivity'

const storageKey = 'berth.collapsedGroups'

function load(): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(storageKey) ?? '[]')
    return Array.isArray(v) ? v.filter((k): k is string => typeof k === 'string') : []
  } catch {
    return []
  }
}

// The groups of the Containers screen the user collapsed, by group key, kept
// in localStorage so they stay collapsed after a restart.
// TODO(linux): check that localStorage survives a restart in WebKitGTK, where
// the page is served from the wails:// scheme.
class Collapsed {
  private keys = new SvelteSet<string>(load())

  has(key: string): boolean {
    return this.keys.has(key)
  }

  // Saving drops the keys of groups that are not in `present`, so projects
  // that are gone do not pile up.
  set(keys: string[], collapsed: boolean, present: string[]) {
    for (const k of keys) {
      if (collapsed) this.keys.add(k)
      else this.keys.delete(k)
    }
    const seen = new Set(present)
    for (const k of [...this.keys]) if (!seen.has(k)) this.keys.delete(k)
    try {
      localStorage.setItem(storageKey, JSON.stringify([...this.keys]))
    } catch {
      // Storage full or unavailable: the state still holds until a restart.
    }
  }
}

export const collapsed = new Collapsed()
