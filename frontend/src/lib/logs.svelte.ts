import { App } from '../../bindings/github.com/YahorSviarchkou/berth'

// What a log view needs of a line, of one container or of a project.
export type LogLine = {
  seq: number
  time: string
  text: string
  level: string
  // A remark of Berth between the lines, not a line of the log.
  mark?: boolean
}

// The lines of a log view. The arrays change in place; `version` tells Svelte
// that they did.
export class LogBuffer<L extends LogLine> {
  version = $state(0)
  // Characters of the longest line since the last clear.
  maxLen = 0
  // Grows with every clear, so the view goes back to the newest line.
  resets = 0
  protected lines: L[] = []
  private shown: L[] = this.lines
  private key = ''
  private test: ((l: L) => boolean) | null = null

  // The most lines kept; trim() drops the oldest ones.
  constructor(public limit: number) {}

  get length(): number {
    return this.lines.length
  }

  clear() {
    this.lines = []
    this.shown = this.test ? [] : this.lines
    this.maxLen = 0
    this.resets++
    this.version++
  }

  append(batch: L[]) {
    for (const l of batch) {
      this.lines.push(l)
      if (this.test?.(l)) this.shown.push(l)
      if (l.text.length > this.maxLen) this.maxLen = l.text.length
    }
    this.trim()
    this.version++
  }

  trim() {
    const extra = this.lines.length - this.limit
    if (extra <= 0) return
    const dropped = this.lines.splice(0, extra)
    if (!this.test) return
    let n = 0
    for (const l of dropped) if (this.shown[n] === l) n++
    this.shown.splice(0, n)
  }

  // Drops the lines in gone, wherever they are.
  protected drop(gone: Set<L>) {
    this.lines = this.lines.filter((l) => !gone.has(l))
    this.shown = this.test ? this.shown.filter((l) => !gone.has(l)) : this.lines
  }

  // The lines that pass test, or all without one. key names the test: only a
  // new key goes through the whole buffer, batches add to the result.
  select(key: string, test: ((l: L) => boolean) | null): L[] {
    if (key !== this.key) {
      this.key = key
      this.test = test
      this.shown = test ? this.lines.filter(test) : this.lines
    }
    return this.shown
  }
}

// What a line costs in SharedLogBuffer: two bytes for each character, the
// most an engine takes, and the object with its other strings.
const lineOverhead = 200
const cost = (l: LogLine) => lineOverhead + 2 * l.text.length

// The lines of several containers under one limit of lines and bytes. A
// container that holds more than its share loses its oldest lines first, so a
// chatty one cannot push out the lines of the others.
export class SharedLogBuffer<L extends LogLine & { src: number }> extends LogBuffer<L> {
  // Lines and bytes held, by container.
  private held = new Map<number, { lines: number; bytes: number }>()
  private bytes = 0
  // Containers that lost lines to the limit since the last clear.
  cut = new Set<number>()

  constructor(
    limit: number,
    private maxBytes: number,
  ) {
    super(limit)
  }

  holds(src: number): boolean {
    return (this.held.get(src)?.lines ?? 0) > 0
  }

  override clear() {
    this.held.clear()
    this.cut.clear()
    this.bytes = 0
    super.clear()
  }

  override append(batch: L[]) {
    for (const l of batch) this.count(l, 1)
    super.append(batch)
  }

  private count(l: L, sign: 1 | -1) {
    let h = this.held.get(l.src)
    if (!h) this.held.set(l.src, (h = { lines: 0, bytes: 0 }))
    h.lines += sign
    h.bytes += sign * cost(l)
    this.bytes += sign * cost(l)
  }

  // Runs through the whole buffer, so it drops a tenth more than it must and
  // then has nothing to do for many batches.
  override trim() {
    if (this.lines.length <= this.limit && this.bytes <= this.maxBytes) return
    const all = [...this.held.values()]
    const maxLines = share(all.map((h) => h.lines), this.limit * 0.9)
    const maxBytes = share(all.map((h) => h.bytes), this.maxBytes * 0.9)
    const gone = new Set<L>()
    for (const l of this.lines) {
      const h = this.held.get(l.src)
      if (!h || (h.lines <= maxLines && h.bytes <= maxBytes)) continue
      gone.add(l)
      this.count(l, -1)
      if (!l.mark) this.cut.add(l.src)
    }
    this.drop(gone)
  }
}

// The most each may hold so that all stay within limit; what the small ones
// leave goes to the large ones. share in internal/logs/merge.go does the same.
function share(sizes: number[], limit: number): number {
  const sorted = [...sizes].sort((a, b) => a - b)
  for (const [i, n] of sorted.entries()) {
    const part = limit / (sorted.length - i)
    if (n > part) return part
    limit -= n
  }
  return Infinity
}

// The one log stream Go runs for the view that shows it. Events can arrive
// before the call that starts a stream has returned its generation, and
// those of a replaced stream after it: only the current one's get to apply.
export class LogStream<E extends { gen: number }> {
  private streaming = false
  // Generation of the stream, 0 until the call returns.
  private gen = 0
  private early: E[] = []
  private calls = 0

  constructor(
    private open: () => Promise<number>,
    private apply: (e: E) => void,
    private onerror: (err: unknown) => void,
  ) {}

  // Replaces the stream on the Go side too, which sends the last lines again.
  start() {
    this.streaming = true
    this.gen = 0
    this.early = []
    const call = ++this.calls
    this.open().then(
      (g) => {
        if (call !== this.calls || !this.streaming) {
          // Stopped or replaced before Go answered. Go keeps a newer stream,
          // so stopping this generation is safe either way.
          if (g) void App.StopLogs(g).catch(() => {})
          return
        }
        this.gen = g
        const held = this.early
        this.early = []
        for (const e of held) this.receive(e)
      },
      (err) => {
        if (call === this.calls) this.onerror(err)
      },
    )
  }

  stop() {
    if (!this.streaming) return
    this.streaming = false
    this.early = []
    // With gen still 0 the callback of start stops the stream once it knows it.
    if (this.gen) void App.StopLogs(this.gen).catch(() => {})
  }

  // The stream is over on the Go side; there is nothing to stop.
  over() {
    this.streaming = false
  }

  receive(e: E) {
    if (!this.streaming) return
    if (this.gen === 0) this.early.push(e)
    else if (e.gen === this.gen) this.apply(e)
  }
}
