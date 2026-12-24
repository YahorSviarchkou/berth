// The snow scene of the winter look, drawn on one canvas over the header:
// showers, drifts on its bottom edge, a small fir tree with a gift box beside
// it, a sleigh, a strip of ice and a snowman.
//
// A running CSS animation or requestAnimationFrame makes the WebView draw at
// the screen's refresh rate, so the scene draws from a timer of its own that
// exists only while something moves. Every motion ends by itself.

const frameMs = 33
// The drifts are a height map in columns of `cell` px from the header's left
// edge. Lengths are CSS px, amounts of snow px² as they lie, times s.
const cell = 2
const maxHeight = 30
// Under the sleigh, where the ice begins.
const thinHeight = 3.6
// What the plough leaves behind.
const thin = 0.7
// The steepest slope snow rests at, in px between neighbouring columns.
const repose = 1.35
// The sharpest edge that stays, as the change of that slope.
const sharpest = 0.3
// Sliding snow stops at the latest this long after the last disturbance.
const settleTime = 2.5
const shakeTime = 1.1
export const lightsTime = 3
// The lid of the gift box is up after this long, and its sparks are out.
const lidTime = 0.35
const sparksTime = 0.9

// The heap in front of the plough that turns into a snowman at the end of a
// stroke, if an earlier stroke ended there too.
const heapReach = 26
const heapSnow = 600
const manSnow = 330
const manTime = 0.7
const manHalf = 11

// A whirl: this many quick strokes to and fro, one after the other in the
// same press, each over a good part of the drifts.
const whirlStrokes = 4
const whirlWithin = 1.5
// A turn back shorter than this is an unsteady hand, not a stroke.
const tremble = 8
const whirlFlakes = 30

// What outlives the canvas.
export interface Snow {
  heights: Float32Array
  // On the branches, 0 to 1.
  tree: number
  // Where the snowman stands.
  man: number | null
  // Seconds the lights still have to twinkle.
  lights: number
}

export function newSnow(): Snow {
  return { heights: new Float32Array(0), tree: 1, man: null, lights: 0 }
}

export interface Layout {
  width: number
  height: number
  ratio: number
  // The free part of the bottom edge, where the drifts lie.
  left: number
  right: number
  // The middle of the tree, the sleigh and the gift box, or null where one
  // has no room.
  tree: number | null
  sleigh: number | null
  gift: number | null
  // The strip of ice under the tabs.
  ice: [number, number] | null
  // Where flakes may fall: the columns between the words.
  gaps: [number, number][]
}

interface Flake {
  // clump: off the tree or the snowman, falls like a stone. fading: thrown
  // up by a whirl and gone before it lands.
  kind: 'shower' | 'clump' | 'whirl' | 'fading'
  x: number
  y: number
  vx: number
  vy: number
  r: number
  alpha: number
  phase: number
  // The snow it adds where it lands, and whether it packs down there.
  snow: number
  packs: boolean
}

interface Stroke {
  from: number
  to: number
  began: number
}

function spread(by: number): number {
  return (Math.random() * 2 - 1) * by
}

function clamp(x: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, x))
}

// The uneven layer that lies there from the start.
function firstLayer(x: number): number {
  return 3.4 + 1.5 * Math.sin(x / 47) + 0.9 * Math.sin(x / 19 + 2) + 0.4 * Math.sin(x / 7.3)
}

// Falling snow packs down, so showers alone never rise above this.
function packedLayer(x: number): number {
  return 6.6 + 2.3 * Math.sin(x / 41 + 1) + 1.4 * Math.sin(x / 17) + 0.4 * Math.sin(x / 7.3)
}

function ramp(d: number, over: number): number {
  const t = clamp(d / over, 0, 1)
  return t * t * (3 - 2 * t)
}

// The tree, its foot in the middle at 0, 0.
const crown = new Path2D('M0-34 6.2-24.5H3.6L9.2-15.5H5.8L12-5H-12L-5.8-15.5H-9.2L-3.6-24.5H-6.2Z')
const branches = [
  { x: 0, y: -31.2, w: 2.6 },
  { x: -3.6, y: -25.4, w: 3 },
  { x: 4.4, y: -25.4, w: 2.2 },
  { x: -6, y: -16.6, w: 3.4 },
  { x: 5.4, y: -16.6, w: 4 },
  { x: -7.4, y: -6.2, w: 4.6 },
  { x: 7, y: -6.2, w: 4.2 },
]
const bulbs = [
  { x: 0.6, y: -26.4, color: '#ffd76a' },
  { x: -2.6, y: -19.6, color: '#ff8f8f' },
  { x: 3, y: -17.4, color: '#8ab4ff' },
  { x: -4.8, y: -10.4, color: '#ffd76a' },
  { x: 0.8, y: -11.6, color: '#ff8f8f' },
  { x: 6, y: -9, color: '#ffd76a' },
]
// The sleigh, its runners at y 0 and its front to the right.
export const sleighHalf = 17
const sleighBody = new Path2D(
  'M-13.5-15.5C-14-9-12.5-5-8-5H7C11.5-5 14-8 14-12C14-14 11.6-14 11.2-12.4C10.6-10.2 8.6-9.6 6-9.6H-4C-7.4-9.6-8.8-12-9.2-15.6C-9.5-18-13.3-18-13.5-15.5Z',
)
const sleighRunners = new Path2D('M-14-.8H11C15.5-.8 17-4 15.4-7M-7.5-5V-.8M5.5-5V-.8')
const sack = new Path2D('M-6.5-9C-8.5-14-6-17-3.2-18L-4.2-20.6H.8L0-18C3-17 4.6-13 3.2-9Z')
// The gift box beside the tree, its foot in the middle at 0, 0.
export const giftHalf = 8
const sparks = [
  { vx: -26, vy: -50, color: '#ffd76a' },
  { vx: -15, vy: -72, color: '#ffffff' },
  { vx: -5, vy: -60, color: '#ff8f8f' },
  { vx: 4, vy: -78, color: '#ffd76a' },
  { vx: 13, vy: -58, color: '#8ab4ff' },
  { vx: 22, vy: -68, color: '#ffd76a' },
]
const balls = [
  { y: -7, r: 7.6 },
  { y: -17.6, r: 5.6 },
  { y: -25.4, r: 4.3 },
]

export class SnowScene {
  private ctx: CanvasRenderingContext2D
  private at: Layout | null = null
  private limits = new Float32Array(0)
  // Where the drifts begin that the plough moves.
  private open = 0
  private flakes: Flake[] = []
  private timer = 0
  private last = 0
  private clock = 0
  private active = false
  private still = false

  // Seconds left of each motion.
  private showering = 0
  private shaking = 0
  private settling = 0
  private growing = 0
  private due = 0
  private sway = 0
  private sparkling = 0

  // The gift box: whether it is to be open, and how far its lid is up, 0 to 1.
  private giftOpen = false
  private lid = 0
  private onopen: (() => void) | null = null

  // The strokes of the plough within one press, the current one last.
  private strokes: Stroke[] = []
  private whirled = false
  // The column left of the pressed blade, which snow does not slide past.
  private blade = -1
  private lastHeap: number | null = null
  // Flakes of a whirl still to land.
  private landing = 0

  constructor(
    private canvas: HTMLCanvasElement,
    private snow: Snow,
    // Told where the snowman stands, or null.
    private onman: (x: number | null) => void,
  ) {
    this.ctx = canvas.getContext('2d')!
  }

  // Motions wait while the window is hidden or has no focus, then finish.
  setActive(on: boolean) {
    this.active = on
    if (on) this.wake()
    else this.halt()
  }

  // Reduced motion: what moves ends at once, and snow moves only with the
  // pointer.
  setStill(on: boolean) {
    this.still = on
    if (!on) return
    this.finish()
    this.draw()
  }

  setLayout(at: Layout) {
    this.at = at
    const columns = Math.ceil(at.width / cell) + 1
    const { heights } = this.snow
    // Only ever grows, so a window made narrower and wide again keeps its drifts.
    if (columns > heights.length) {
      const grown = new Float32Array(columns)
      grown.set(heights)
      for (let i = heights.length; i < columns; i++) grown[i] = firstLayer(i * cell) + this.mound(i * cell)
      this.snow.heights = grown
    }
    this.open = at.sleigh === null ? at.left : at.sleigh + sleighHalf + 4
    // Thin towards the navigation and the bell.
    this.limits = new Float32Array(columns)
    for (let i = 0; i < columns; i++) {
      const x = i * cell
      if (x <= at.left || x >= at.right) continue
      const hill = (maxHeight - thinHeight) * ramp(x - this.open, 110)
      this.limits[i] = (thinHeight * ramp(x - at.left, 36) + hill) * ramp(at.right - x, 80)
    }
    this.canvas.width = Math.round(at.width * at.ratio)
    this.canvas.height = Math.round(at.height * at.ratio)
    this.onman(this.man)
    this.draw()
  }

  // Starts the timer if something is to move.
  wake() {
    if (this.still || this.at?.tree === null) this.snow.lights = 0
    if (this.timer || !this.active || !this.moving) return
    this.last = performance.now()
    this.timer = window.setInterval(() => this.tick(), frameMs)
  }

  // Snow falls for `seconds`; a shower under way is not made longer.
  shower(seconds: number) {
    if (this.still || this.showering > 0) return
    this.showering = seconds
    this.wake()
  }

  shake() {
    if (this.still || !this.at || this.at.tree === null) return
    this.shaking = shakeTime
    const fallen = Math.round(this.snow.tree * 16)
    this.snow.tree = 0
    for (let n = 0; n < fallen; n++) {
      const from = branches[n % branches.length]
      const r = 1 + Math.random() * 0.9
      this.addClump(this.at.tree + from.x + spread(from.w), from.y, from.x * 1.5 + spread(14), r, r * r * 6, true)
    }
    this.wake()
  }

  // The snowman falls apart; its snow stays.
  topple() {
    const x = this.man
    if (x === null) return
    this.setMan(null)
    if (this.still) {
      this.land(x, manSnow, false)
      this.settle()
      this.draw()
      return
    }
    const parts = 18
    for (let n = 0; n < parts; n++) {
      const ball = balls[n % balls.length]
      this.addClump(x + spread(ball.r), ball.y + spread(ball.r), spread(34), 1.4 + Math.random() * 1.2, manSnow / parts, false)
    }
    this.wake()
  }

  // Lifts the lid of the gift box, with a few sparks, and then calls onopen.
  // The lid stays up until closeGift.
  openGift(onopen: () => void) {
    if (this.giftOpen) return
    this.giftOpen = true
    this.onopen = onopen
    if (this.still) {
      this.finish()
      this.draw()
      return
    }
    this.sparkling = sparksTime
    this.wake()
  }

  closeGift() {
    this.giftOpen = false
    if (this.still) {
      this.finish()
      this.draw()
      return
    }
    this.wake()
  }

  press(x: number, time: number) {
    this.strokes = [{ from: x, to: x, began: time }]
    this.whirled = false
  }

  // Pushes the snow from where the pointer was to x.
  drag(x: number, time: number) {
    const was = this.strokes.at(-1)
    if (!this.at || !was || x === was.to) return
    const from = was.to
    const turned = (x - from) * (was.to - was.from) < 0
    if (!turned) was.to = x
    else if (this.strokes.length > 1 && Math.abs(was.to - was.from) < tremble) {
      this.strokes.pop()
      this.strokes.at(-1)!.to = x
    } else this.strokes.push({ from, to: x, began: time })
    this.plough(from, x)
    if (this.shaken(time)) this.whirl()
    if (this.still) {
      // The heap slides only at the end of the stroke.
      this.draw()
      return
    }
    this.settling = settleTime
    this.wake()
  }

  release() {
    const last = this.strokes.at(-1)
    this.strokes = []
    this.blade = -1
    if (!last) return
    if (this.whirled) this.lastHeap = null
    else if (last.to !== last.from) this.build(last.to + Math.sign(last.to - last.from) * (heapReach - 6))
    if (this.still) {
      this.settle()
      this.draw()
      return
    }
    // Nothing holds the heap any more.
    this.settling = settleTime
    this.wake()
  }

  dispose() {
    this.onopen = null
    this.finish()
    this.active = false
    this.at = null
    this.canvas.width = this.canvas.height = 0
  }

  private get moving(): boolean {
    return (
      this.showering > 0 ||
      this.shaking > 0 ||
      this.settling > 0 ||
      this.growing > 0 ||
      this.sparkling > 0 ||
      this.lid !== Number(this.giftOpen) ||
      this.snow.lights > 0 ||
      this.flakes.length > 0
    )
  }

  // Where the snowman stands in this window, clear of the tree and the ends.
  private get man(): number | null {
    if (!this.at || this.snow.man === null) return null
    const { tree } = this.at
    return tree === null ? null : clamp(this.snow.man, this.open + manHalf + 8, tree - 14 - manHalf)
  }

  private setMan(x: number | null) {
    this.snow.man = x
    this.growing = 0
    this.onman(this.man)
  }

  private halt() {
    window.clearInterval(this.timer)
    this.timer = 0
  }

  private finish() {
    this.halt()
    if (this.at) for (const f of this.flakes) if (f.x > this.at.left && f.x < this.at.right) this.arrive(f)
    this.flakes = []
    this.showering = this.shaking = this.growing = this.sway = this.sparkling = this.snow.lights = 0
    this.settle()
    this.lid = Number(this.giftOpen)
    this.opened()
  }

  // Tells once that the lid is up.
  private opened() {
    if (this.lid < 1) return
    const { onopen } = this
    this.onopen = null
    onopen?.()
  }

  private tick() {
    const now = performance.now()
    const dt = Math.min(0.06, (now - this.last) / 1000)
    this.last = now
    this.step(dt)
    this.draw()
    if (!this.moving) this.halt()
  }

  private step(dt: number) {
    if (!this.at) return
    this.clock += dt
    if (this.showering > 0) {
      this.showering = Math.max(0, this.showering - dt)
      this.snow.tree = Math.min(1, this.snow.tree + 0.12 * dt)
      // About one flake a second for every 100 px of open header.
      const open = this.at.gaps.reduce((sum, [a, b]) => sum + b - a, 0)
      for (this.due += (open / 100) * dt; this.due >= 1; this.due--) this.addFlake(Math.random() * open)
    }
    this.snow.lights = Math.max(0, this.snow.lights - dt)
    this.growing = Math.max(0, this.growing - dt)
    this.shaking = Math.max(0, this.shaking - dt)
    this.sparkling = Math.max(0, this.sparkling - dt)
    this.lid = clamp(this.lid + ((this.giftOpen ? 1 : -1) * dt) / lidTime, 0, 1)
    this.opened()
    // Follows the time left, so a click in the middle does not jerk the tree.
    this.sway = this.shaking > 0 ? this.sway + (this.shaking / shakeTime - this.sway) * 0.4 : 0

    this.flakes = this.flakes.filter((f) => !this.move(f, dt))

    if (this.settling > 0) {
      this.settling = Math.max(0, this.settling - dt)
      let slid = false
      for (let n = 0; n < 8; n++) slid = this.slide() || slid
      if (!slid) this.settling = 0
    }
  }

  private addFlake(along: number) {
    for (const [a, b] of this.at!.gaps) {
      if (along > b - a) {
        along -= b - a
        continue
      }
      const r = 1 + Math.random() * 0.9
      this.flakes.push({
        kind: 'shower',
        x: a + along,
        y: -r,
        vx: 0,
        vy: 11 + r * 4 + Math.random() * 3,
        r,
        alpha: 0.35 + r * 0.17,
        phase: Math.random() * 6.3,
        snow: r * r * 9,
        packs: true,
      })
      return
    }
  }

  private addClump(x: number, y: number, vx: number, r: number, snow: number, packs: boolean) {
    const foot = this.at!.height
    const vy = -Math.random() * 14
    this.flakes.push({ kind: 'clump', x, y: foot + y, vx, vy, r, alpha: 0.95, phase: 0, snow, packs })
  }

  // Moves a flake and says whether it is gone: landed on a drift, or out at
  // the bottom.
  private move(f: Flake, dt: number): boolean {
    const { height, left, right } = this.at!
    if (f.kind === 'clump') f.vy += 130 * dt
    if (f.kind === 'fading') {
      f.alpha -= 0.33 * dt
      if (f.alpha <= 0) return true
    }
    if (f.kind === 'whirl' || f.kind === 'fading') {
      // The air slows it down to a gentle fall.
      f.vy += (15 + f.r * 3 - f.vy) * 3 * dt
      f.vx -= f.vx * 2 * dt
      f.y = Math.max(f.r + 1, f.y)
    }
    const drift = f.kind === 'clump' ? 0 : Math.cos(this.clock * 1.3 + f.phase) * 3
    f.y += f.vy * dt
    f.x += (f.vx + drift) * dt
    if (f.kind !== 'shower') f.x = clamp(f.x, left + 4, right - 4)
    if (f.x <= left || f.x >= right) return f.y > height + f.r
    if (f.vy < 0 || f.y < height - this.depth(Math.round(f.x / cell))) return false
    this.arrive(f)
    return true
  }

  private arrive(f: Flake) {
    if (f.kind === 'fading') return
    if (f.kind !== 'whirl') {
      this.land(f.x, f.snow, f.packs)
      return
    }
    // The flakes of a whirl bring back the first layer together, and no more
    // than that when the plough goes on under them.
    const [first, end] = this.ends()
    const layer = (i: number) => Math.min(firstLayer(i * cell) + this.mound(i * cell), this.limits[i])
    let short = 0
    let gaps = 0
    for (let i = first; i <= end; i++) {
      short += layer(i) - this.depth(i)
      gaps += Math.max(0, layer(i) - this.depth(i))
    }
    const part = short > 0 ? short / this.landing / gaps : 0
    for (let i = first; i <= end; i++) this.add(i, Math.max(0, layer(i) - this.depth(i)) * part)
    this.landing--
    this.settling = settleTime
  }

  // The snow around the foot of the tree.
  private mound(x: number): number {
    const tree = this.at?.tree ?? null
    return tree === null ? 0 : 3 * Math.exp(-(((x - tree) / 18) ** 2))
  }

  // How deep the snow lies in a column of the layout.
  private depth(i: number): number {
    return Math.min(this.snow.heights[i], this.limits[i])
  }

  // Adds up to `height` to a column and returns what found no room.
  private add(i: number, height: number, limit = this.limits[i]): number {
    const lies = this.depth(i)
    const part = clamp(limit - lies, 0, height)
    this.snow.heights[i] = lies + part
    return height - part
  }

  // Spreads snow softly around x. Snow that packs down adds less the deeper
  // it lies there; of other snow, what is too much there goes further out.
  private land(x: number, snow: number, packs: boolean) {
    const [first, end] = this.ends()
    const at = clamp(Math.round(x / cell), first, end)
    const reach = 8
    let left = snow / cell
    for (let k = 1 - reach; k < reach; k++) {
      const i = at + k
      const part = (snow / cell / reach) * (1 - Math.abs(k) / reach)
      if (i < first || i > end) continue
      const level = packedLayer(i * cell) + this.mound(i * cell)
      if (packs) this.add(i, part * clamp(1.3 - (1.3 * this.depth(i)) / level, 0, 1))
      else left -= part - this.add(i, part)
    }
    this.settling = settleTime
    if (packs) return
    for (let k = 0; left > 0.01 && (at - k >= first || at + k <= end); k++) {
      if (at - k >= first) left = this.add(at - k, left)
      if (at + k <= end) left = this.add(at + k, left)
    }
  }

  // The first and the last column of the drifts.
  private ends(): [number, number] {
    return [Math.ceil(this.at!.left / cell), Math.floor(this.at!.right / cell)]
  }

  private plough(from: number, to: number) {
    // It stops at the sleigh.
    const first = Math.ceil(this.open / cell)
    const end = this.ends()[1]
    const dir = to > from ? 1 : -1
    const column = (x: number) => clamp(Math.round(x / cell), first, end)
    const last = column(to)
    for (let i = column(from); i !== last; i += dir) {
      const load = Math.max(0, this.depth(i) - thin)
      this.snow.heights[i] = this.depth(i) - load
      // What does not fit on the heap ahead spills over the blade.
      this.snow.heights[i] += this.heapUp(i + dir, dir, load, first, end)
    }
    this.blade = dir > 0 ? last - 1 : last
  }

  // Adds snow to the heap in front of the blade, which slopes down from it,
  // and returns what found no room.
  private heapUp(from: number, dir: number, load: number, first: number, end: number): number {
    const room = (peak: number, fill: boolean) => {
      let sum = 0
      for (let j = from, top = peak; top > 0 && j >= first && j <= end; j += dir, top -= repose) {
        const free = Math.max(0, Math.min(top, this.limits[j]) - this.depth(j))
        if (fill) this.add(j, free)
        sum += free
      }
      return sum
    }
    let low = 0
    let high = maxHeight
    if (room(high, false) > load) {
      for (let n = 0; n < 12; n++) {
        const peak = (low + high) / 2
        if (room(peak, false) > load) high = peak
        else low = peak
      }
      high = low
    }
    return load - room(high, true)
  }

  // Whether the last strokes were a quick shake over a wide stretch.
  private shaken(now: number): boolean {
    if (this.still || this.whirled || this.landing > 0) return false
    const wide = clamp((this.at!.right - this.open) * 0.25, 90, 140)
    const last = this.strokes.slice(-whirlStrokes)
    return (
      last.length === whirlStrokes &&
      now - last[0].began <= whirlWithin * 1000 &&
      last.every((s) => Math.abs(s.to - s.from) >= wide)
    )
  }

  // Throws up all the snow. What comes down again is the first layer, so the
  // play can start over; the rest fades away in the air.
  private whirl() {
    this.whirled = true
    const swept = this.strokes.slice(-whirlStrokes).flatMap((s) => [s.from, s.to])
    const [first, end] = this.ends()
    let lifted = 0
    let layer = 0
    for (let i = Math.ceil(this.open / cell); i <= end; i++) {
      lifted += this.depth(i)
      layer += Math.min(firstLayer(i * cell) + this.mound(i * cell), this.limits[i])
      this.snow.heights[i] = Math.min(this.depth(i), thin)
    }
    const { man } = this
    if (man !== null && man > Math.min(...swept) - manHalf && man < Math.max(...swept) + manHalf) {
      this.setMan(null)
      lifted += manSnow / cell
    }
    this.landing = Math.round(whirlFlakes * clamp(layer / lifted, 0.4, 1))
    const from = Math.max(first, Math.ceil(this.open / cell))
    for (let n = 0; n < whirlFlakes; n++) {
      const r = 1.1 + Math.random() * 1.3
      this.flakes.push({
        // Every so many of them lands, all along the drifts.
        kind: (n * this.landing) % whirlFlakes < this.landing ? 'whirl' : 'fading',
        x: (from + ((end - from) * (n + Math.random())) / whirlFlakes) * cell,
        y: this.at!.height - 4 - Math.random() * 6,
        vx: spread(70),
        vy: -50 - Math.random() * 110,
        r,
        alpha: 0.45 + r * 0.17,
        phase: Math.random() * 6.3,
        snow: 0,
        packs: false,
      })
    }
  }

  // At the end of a stroke: a big enough heap around x that more than one
  // stroke made becomes the snowman.
  private build(x: number) {
    const again = this.lastHeap !== null && Math.abs(this.lastHeap - x) < heapReach * 2
    this.lastHeap = x
    if (!again || !this.at || this.at.tree === null || this.snow.man !== null) return
    const [first, end] = this.ends()
    const from = Math.max(first, Math.round((x - heapReach) / cell))
    const to = Math.min(end, Math.round((x + heapReach) / cell))
    let heap = 0
    let middle = 0
    for (let i = from; i <= to; i++) {
      heap += this.depth(i) * cell
      middle += this.depth(i) * cell * i * cell
    }
    if (heap < heapSnow) return
    for (let i = from; i <= to; i++) this.snow.heights[i] = this.depth(i) * (1 - manSnow / heap)
    this.lastHeap = null
    this.setMan(middle / heap)
    if (this.still) return
    this.settling = settleTime
    this.growing = manTime
    this.wake()
  }

  // One pass of snow sliding off slopes that are too steep and rounding sharp
  // edges; false once all of it rests.
  private slide(): boolean {
    const [first, end] = this.ends()
    let slid = false
    for (let i = first; i < end; i++) {
      const over = this.depth(i) - this.depth(i + 1)
      const excess = Math.abs(over) - repose
      if (excess >= 0.04) slid = this.transfer(over > 0 ? i : i + 1, over > 0 ? i + 1 : i, excess * 0.4) || slid
    }
    for (let i = first + 1; i < end; i++) {
      const bend = 2 * this.depth(i) - this.depth(i - 1) - this.depth(i + 1)
      if (Math.abs(bend) < sharpest) continue
      for (const next of [i - 1, i + 1]) {
        const moved = bend > 0 ? this.transfer(i, next, bend * 0.16) : this.transfer(next, i, -bend * 0.16)
        slid = moved || slid
      }
    }
    return slid
  }

  private transfer(from: number, to: number, height: number): boolean {
    if (Math.min(from, to) === this.blade) return false
    const part = Math.min(height, this.depth(from), this.limits[to] - this.depth(to))
    if (part <= 0.005) return false
    this.snow.heights[from] = this.depth(from) - part
    this.snow.heights[to] = this.depth(to) + part
    return true
  }

  private settle() {
    if (this.at) for (let n = 0; n < 400 && this.slide(); n++);
    this.settling = 0
  }

  private draw() {
    if (!this.at) return
    const { ctx, man } = this
    const { width, height, ratio, tree, sleigh, gift } = this.at
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
    ctx.clearRect(0, 0, width, height)
    if (this.at.ice) this.drawIce(this.at.ice, height)
    this.drawFlakes((f) => f.kind !== 'clump')
    // They stand on the drift, a little sunk in, and further on a hill that
    // would lift them out of the header.
    const foot = (x: number, tall: number) =>
      height - clamp(this.depth(Math.round(x / cell)) - 2.5, 0, height - tall - 3)
    if (tree !== null) this.drawTree(tree, foot(tree, 36))
    if (man !== null) this.drawMan(man, foot(man, 30))
    this.drawFlakes((f) => f.kind === 'clump')
    this.drawDrifts(height)
    if (sleigh !== null) this.drawSleigh(sleigh, height - 1.6)
    if (gift !== null) this.drawGift(gift, height - 1.6)
  }

  private dot(x: number, y: number, r: number, color: string | CanvasGradient) {
    const { ctx } = this
    ctx.fillStyle = color
    ctx.beginPath()
    ctx.arc(x, y, r, 0, Math.PI * 2)
    ctx.fill()
  }

  private drawFlakes(which: (f: Flake) => boolean) {
    for (const f of this.flakes) {
      if (!which(f)) continue
      this.ctx.globalAlpha = f.alpha
      this.dot(f.x, f.y, f.r, '#dbe7f5')
    }
    this.ctx.globalAlpha = 1
  }

  private drawTree(x: number, foot: number) {
    const { ctx } = this
    ctx.save()
    ctx.translate(x, foot)
    ctx.rotate(0.13 * this.sway * Math.sin(this.clock * 34))
    ctx.fillStyle = '#6b5544'
    ctx.fillRect(-1.6, -6, 3.2, 8)
    ctx.fillStyle = ctx.strokeStyle = '#2f7a5a'
    ctx.lineWidth = 1.6
    ctx.lineJoin = ctx.lineCap = 'round'
    ctx.fill(crown)
    ctx.stroke(crown)

    const { tree } = this.snow
    if (tree > 0.02) {
      ctx.strokeStyle = '#dbe7f5'
      ctx.lineWidth = 1 + tree * 1.2
      ctx.beginPath()
      for (const b of branches) {
        ctx.moveTo(b.x - (b.w * tree) / 2, b.y)
        ctx.lineTo(b.x + (b.w * tree) / 2, b.y)
      }
      ctx.stroke()
    }

    const twinkles = this.shaking > 0 || this.snow.lights > 0
    bulbs.forEach((b, n) => {
      const lit = twinkles ? 0.6 + 0.5 * Math.sin(this.clock * 11 + n * 2.1) : 0.4
      const glow = ctx.createRadialGradient(b.x, b.y, 0.8, b.x, b.y, 3 + 3 * lit)
      glow.addColorStop(0, b.color)
      glow.addColorStop(1, `${b.color}00`)
      ctx.globalAlpha = 0.35 + 0.45 * lit
      this.dot(b.x, b.y, 3 + 3 * lit, glow)
      ctx.globalAlpha = 1
      this.dot(b.x, b.y, 1.2 + 0.4 * lit, b.color)
      ctx.globalAlpha = lit * 0.9
      this.dot(b.x, b.y, 0.8, '#ffffff')
    })
    ctx.restore()
  }

  private drawMan(x: number, foot: number) {
    const { ctx } = this
    ctx.save()
    ctx.translate(x, foot)
    const t = this.growing / manTime
    ctx.scale(1 - t * t * 0.4, 1 - t * t)
    for (const b of balls) {
      this.dot(0, b.y, b.r, '#a9bace')
      this.dot(-0.5, b.y - 0.6, b.r - 0.7, '#e8eff8')
    }
    ctx.strokeStyle = '#5b9dff'
    ctx.lineWidth = 2.2
    ctx.lineCap = 'round'
    ctx.beginPath()
    ctx.moveTo(-3.6, -21.8)
    ctx.quadraticCurveTo(0, -20.4, 3.6, -21.8)
    ctx.moveTo(2.4, -21.2)
    ctx.lineTo(3.2, -17)
    ctx.stroke()
    this.dot(-1.6, -26.6, 0.75, '#17191c')
    this.dot(1.6, -26.6, 0.75, '#17191c')
    ctx.fillStyle = '#f0883e'
    ctx.beginPath()
    ctx.moveTo(-0.4, -25.8)
    ctx.lineTo(5, -24.6)
    ctx.lineTo(-0.4, -24)
    ctx.fill()
    ctx.restore()
  }

  private drawDrifts(foot: number) {
    const { ctx } = this
    const [first, end] = this.ends()
    if (end <= first) return
    ctx.beginPath()
    ctx.moveTo(first * cell, foot)
    for (let i = first; i <= end; i++) ctx.lineTo(i * cell, foot - this.depth(i))
    ctx.lineTo(end * cell, foot)
    const shade = ctx.createLinearGradient(0, foot - maxHeight, 0, foot)
    shade.addColorStop(0, '#f1f6fc')
    shade.addColorStop(0.6, '#dfe9f5')
    shade.addColorStop(1, '#8c9db2')
    ctx.fillStyle = shade
    ctx.fill()
  }

  private drawSleigh(x: number, foot: number) {
    const { ctx } = this
    ctx.save()
    ctx.translate(x, foot)
    ctx.lineJoin = ctx.lineCap = 'round'
    ctx.fillStyle = '#5b9dff'
    ctx.fillRect(3.6, -15.4, 6, 6.4)
    ctx.fillStyle = '#ffd76a'
    ctx.fillRect(5.9, -15.4, 1.4, 6.4)
    ctx.fillStyle = '#8d6e52'
    ctx.fill(sack)
    ctx.strokeStyle = '#ffd76a'
    ctx.lineWidth = 1.2
    ctx.beginPath()
    ctx.moveTo(-3.4, -18)
    ctx.lineTo(0.2, -18)
    ctx.stroke()
    ctx.strokeStyle = '#d5dfeb'
    ctx.lineWidth = 1.5
    ctx.stroke(sleighRunners)
    ctx.fillStyle = '#e5534b'
    ctx.fill(sleighBody)
    ctx.restore()
  }

  private drawGift(x: number, foot: number) {
    const { ctx } = this
    ctx.save()
    ctx.translate(x, foot)
    ctx.fillStyle = '#5b9dff'
    ctx.fillRect(-6, -9, 12, 9)
    ctx.fillStyle = '#ffd76a'
    ctx.fillRect(-1.1, -9, 2.2, 9)

    if (this.sparkling > 0) {
      const t = sparksTime - this.sparkling
      ctx.globalAlpha = this.sparkling / sparksTime
      for (const s of sparks) this.dot(s.vx * t, -10 + s.vy * t + 45 * t * t, 1.1, s.color)
      ctx.globalAlpha = 1
    }

    // The lid tips back around its right end.
    const up = ramp(this.lid, 1)
    ctx.translate(7, -9 - up * 1.5)
    ctx.rotate(up * 0.65)
    ctx.translate(-7, 0)
    ctx.fillStyle = '#7db1ff'
    ctx.fillRect(-7, -3, 14, 3)
    ctx.fillStyle = ctx.strokeStyle = '#ffd76a'
    ctx.fillRect(-1.1, -3, 2.2, 3)
    ctx.lineWidth = 1.2
    for (const side of [-1, 1]) {
      ctx.beginPath()
      ctx.ellipse(side * 2, -4.6, 2, 1.2, side * -0.5, 0, Math.PI * 2)
      ctx.stroke()
    }
    ctx.restore()
  }

  // Dark enough for the underline of the open tab to stand out.
  private drawIce([from, to]: [number, number], foot: number) {
    const { ctx } = this
    const fade = (color: string) => {
      const along = ctx.createLinearGradient(from, 0, to, 0)
      along.addColorStop(0, `${color}00`)
      along.addColorStop(24 / (to - from), color)
      along.addColorStop(1 - 30 / (to - from), color)
      along.addColorStop(1, `${color}00`)
      return along
    }
    ctx.fillStyle = fade('#34495b')
    ctx.fillRect(from, foot - 2.4, to - from, 2.4)
    ctx.fillStyle = fade('#5f819a')
    ctx.fillRect(from, foot - 2.4, to - from, 0.6)
    // Marks of skates.
    ctx.strokeStyle = '#cfe6f7'
    ctx.lineWidth = 0.7
    ctx.globalAlpha = 0.55
    ctx.beginPath()
    for (let x = from + 26, n = 0; x < to - 50; x += 23 + ((n * 17) % 31), n++) {
      ctx.moveTo(x, foot - 0.6 - (n % 2) * 0.5)
      ctx.lineTo(x + 7 + ((n * 5) % 9), foot - 1.3 + (n % 2) * 0.6)
    }
    ctx.stroke()
    ctx.globalAlpha = 1
  }
}
