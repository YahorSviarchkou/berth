import { Clipboard } from '@wailsio/runtime'

// The code Go gives errors the UI acts on (marshalError in errors.go),
// or '' for any other error.
export function errorCode(err: unknown): string {
  const cause = (err as { cause?: { code?: unknown } } | null)?.cause
  return typeof cause?.code === 'string' ? cause.code : ''
}

export function errorText(err: unknown): string {
  if (err instanceof Error) return err.message
  if (typeof err === 'string') return err
  return String(err)
}

export type ToastKind = 'info' | 'warn' | 'error'
export type Toast = { id: number; text: string; kind: ToastKind; notice: boolean }

// Toasts of notifications on screen at once; the panel has them all.
const maxNotices = 3

class Toasts {
  items: Toast[] = $state([])
  private next = 1

  show(text: string, kind: ToastKind = 'info', notice = false) {
    const id = this.next++
    if (notice) {
      const shown = this.items.filter((t) => t.notice)
      if (shown.length >= maxNotices) this.dismiss(shown[0].id)
    }
    this.items.push({ id, text, kind, notice })
    setTimeout(() => this.dismiss(id), kind === 'info' ? 3000 : 6000)
  }

  error(err: unknown) {
    this.show(errorText(err), 'error')
  }

  dismiss(id: number) {
    this.items = this.items.filter((t) => t.id !== id)
  }
}

export const toasts = new Toasts()

export async function copyText(text: string, done = 'Copied') {
  try {
    await Clipboard.SetText(text)
    toasts.show(done)
  } catch (err) {
    toasts.error(err)
  }
}

// Runs a call that has nothing to return and shows its error as a toast.
export async function attempt(call: () => Promise<unknown>): Promise<boolean> {
  try {
    await call()
    return true
  } catch (err) {
    toasts.error(err)
    return false
  }
}

export type ConfirmRequest = {
  title: string
  message?: string
  items: string[]
  warning?: string
  // When set, the confirm button stays disabled until this checkbox is ticked.
  acknowledge?: string
  confirmLabel: string
  // The confirm button's look: red for what deletes, the default, or the
  // primary colour for what only runs.
  tone?: 'danger' | 'primary'
}

type Pending = ConfirmRequest & { resolve: (ok: boolean) => void }

class Confirm {
  current: Pending | null = $state(null)

  ask(req: ConfirmRequest): Promise<boolean> {
    this.current?.resolve(false)
    return new Promise((resolve) => {
      this.current = { ...req, resolve }
    })
  }

  close(ok: boolean) {
    const c = this.current
    this.current = null
    c?.resolve(ok)
  }
}

export const confirm = new Confirm()

// Full-screen logs hide everything around the log pane: the app's header
// and footer and the rest of the details screen. Not persisted.
class Layout {
  logsFullScreen = $state(false)
}

export const layout = new Layout()
