import { lightsTime, newSnow, type Snow, type SnowScene } from './snowscene'

// What the gift box in the header says.
export const greeting = {
  title: 'Happy New Year!',
  text: 'Wishing you fair winds, calm seas and zero restarts.',
}

const storageKey = 'berth.winterLook'

function load(): boolean {
  try {
    return JSON.parse(localStorage.getItem(storageKey) ?? 'true') !== false
  } catch {
    return true
  }
}

// The winter look in the header: a hat on the logo, a snow scene and a gift
// box with a greeting, on unless the user turned it off. To take it out, delete this
// module, snowscene.ts and Winter.svelte with their lines in App.svelte,
// VersionPopover.svelte and notices.svelte.ts.
class Winter {
  on = $state(load())
  // The shower at the start of Berth began.
  greeted = false
  scene: SnowScene | null = null
  private kept: Snow | null = null

  // Kept while full-screen logs take the header away.
  get snow(): Snow {
    return (this.kept ??= newSnow())
  }

  set(on: boolean) {
    this.on = on
    if (!on) this.kept = null
    try {
      localStorage.setItem(storageKey, JSON.stringify(on))
    } catch {
      // Storage full or unavailable: the choice still holds until a restart.
    }
  }

  // A run ended well: the lights on the tree twinkle, once the window has the
  // focus.
  celebrate() {
    if (!this.on) return
    this.snow.lights = lightsTime
    this.scene?.wake()
  }
}

export const winter = new Winter()
