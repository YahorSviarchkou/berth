const storageKey = 'berth.winterLook'

function load(): boolean {
  try {
    return JSON.parse(localStorage.getItem(storageKey) ?? 'true') !== false
  } catch {
    return true
  }
}

// The winter look of 0.2.5: a hat on the logo and snow in the header, on
// unless the user turned it off. To take it out, delete this module and
// Winter.svelte with their lines in App.svelte and VersionPopover.svelte.
class Winter {
  on = $state(load())

  set(on: boolean) {
    this.on = on
    try {
      localStorage.setItem(storageKey, JSON.stringify(on))
    } catch {
      // Storage full or unavailable: the choice still holds until a restart.
    }
  }
}

export const winter = new Winter()
