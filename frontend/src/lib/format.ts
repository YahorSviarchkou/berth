const units = ['B', 'KB', 'MB', 'GB', 'TB']

export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return '—'
  let v = n
  let u = 0
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024
    u++
  }
  if (u === 0) return `${Math.round(v)} B`
  const text = v < 10 ? v.toFixed(1).replace(/\.0$/, '') : String(Math.round(v))
  return `${text} ${units[u]}`
}

export function formatPercent(n: number, digits = 1): string {
  if (!Number.isFinite(n)) return '—'
  return `${n.toFixed(digits)}%`
}

// Docker reports list times as Unix seconds and inspect times as RFC 3339.
export function toDate(t: number | string | Date): Date | null {
  if (t instanceof Date) return t
  if (typeof t === 'number') return t > 0 ? new Date(t * 1000) : null
  if (!t || t.startsWith('0001-01-01')) return null
  const d = new Date(t)
  return Number.isNaN(d.getTime()) ? null : d
}

export function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? '' : 's'}`
}

export function relativeTime(t: number | string | Date, now = Date.now()): string {
  const d = toDate(t)
  if (!d) return '—'
  const s = Math.max(0, Math.round((now - d.getTime()) / 1000))
  if (s < 60) return 'just now'
  const m = Math.floor(s / 60)
  if (m < 60) return `${plural(m, 'minute')} ago`
  const h = Math.floor(m / 60)
  if (h < 24) return `${plural(h, 'hour')} ago`
  const days = Math.floor(h / 24)
  if (days < 14) return `${plural(days, 'day')} ago`
  if (days < 30) return `${plural(Math.floor(days / 7), 'week')} ago`
  if (days < 365) return `${plural(Math.floor(days / 30), 'month')} ago`
  return `${plural(Math.floor(days / 365), 'year')} ago`
}

export function compactSince(t: number | string | Date, now = Date.now()): string {
  const d = toDate(t)
  if (!d) return ''
  return compactSeconds((now - d.getTime()) / 1000)
}

export function compactSeconds(seconds: number): string {
  const s = Math.max(0, Math.round(seconds))
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h}h`
  const days = Math.floor(h / 24)
  if (days < 14) return `${days}d`
  if (days < 30) return `${Math.floor(days / 7)}w`
  if (days < 365) return `${Math.floor(days / 30)}mo`
  return `${Math.floor(days / 365)}y`
}

// "11m ago". Seconds are left out: the clocks of the screens that show this
// move in steps, or stand still for a stopped container.
export function compactAgo(seconds: number): string {
  return Math.round(seconds) < 60 ? 'just now' : `${compactSeconds(seconds)} ago`
}

export function shortId(id: string): string {
  return id.replace(/^sha256:/, '').slice(0, 12)
}

function pad(n: number, w = 2): string {
  return String(n).padStart(w, '0')
}

export function formatLogTime(t: string): string {
  const d = toDate(t)
  if (!d) return ''
  return (
    `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ` +
    `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`
  )
}

// Display only: the frontend does not know $HOME, so it shortens the usual home prefixes.
export function abbreviateHome(path: string): string {
  return path.replace(/^\/home\/[^/]+(?=\/|$)/, '~').replace(/^[A-Za-z]:\\Users\\[^\\]+(?=\\|$)/, '~')
}

// Shortens text to at most max characters by cutting out its middle, where a
// long path such as an overlay2 directory differs least.
export function middleEllipsis(text: string, max: number): string {
  if (text.length <= max) return text
  const keep = max - 1
  const head = Math.ceil(keep / 2)
  return `${text.slice(0, head)}…${text.slice(text.length - (keep - head))}`
}

// Quotes a word for a POSIX shell where it needs it, as shellQuote in
// internal/apps/spec.go does.
export function shellQuote(word: string): string {
  if (/^[A-Za-z0-9\-_./:=@%+,]+$/.test(word)) return word
  return `'${word.replaceAll("'", `'\\''`)}'`
}

export function dirname(path: string): string {
  const i = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'))
  if (i < 0) return path
  if (i === 0) return path.slice(0, 1)
  return path.slice(0, i)
}

export function relativeTo(dir: string, path: string): string {
  if (!dir) return path
  for (const sep of ['/', '\\']) {
    const prefix = dir.endsWith(sep) ? dir : dir + sep
    if (path.startsWith(prefix)) return path.slice(prefix.length)
  }
  return path
}

// What is missing, without its path: "Project folder not found" of
// "project folder not found: /home/me/shop" (CheckFiles in Go).
export function missingWhat(text: string): string {
  const what = text.split(': ', 1)[0]
  return what.charAt(0).toUpperCase() + what.slice(1)
}
