import { Browser, Events } from '@wailsio/runtime'
import { UpdateAvailable, UpdateCheck } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { Notice, Status } from '../../bindings/github.com/YahorSviarchkou/berth/internal/update'
import { attempt, errorCode, errorText } from './ui.svelte'

const checkErrors: Record<string, string> = {
  'update-unreachable': 'Could not reach GitHub. Try again later.',
  'update-bad-answer': 'GitHub did not answer as expected. Try again later.',
  'update-not-saved': 'Could not save update.json in the config folder, so Berth did not check.',
}

// A newer Berth release, found by Go at startup, when the window is shown
// again after a day, or when the user checks from the version popover. The
// footer chip shows while one exists; the toast shows once per start until
// it is dismissed for that version. A manual check answers in the popover,
// never with the toast.
class Update {
  notice: Notice | null = $state(null)
  toast = $state(false)

  popover = $state(false)
  status: Status | null = $state(null)
  checking = $state(false)
  // A check ran since the popover opened, so "latest version" can be said.
  checked = $state(false)
  error = $state('')
  private started = false

  start() {
    if (this.started) return
    this.started = true
    Events.On(UpdateAvailable, (ev) => this.set(ev.data))
    // The tray's Check for updates….
    Events.On(UpdateCheck, () => void this.openPopover(true))
    // The event may have fired before this window loaded.
    App.UpdateNotice()
      .then((n) => n && this.set(n))
      .catch(() => {})
  }

  private set(n: Notice) {
    const fresh = this.notice?.version !== n.version
    this.notice = n
    if (fresh && !n.dismissed) this.toast = true
  }

  async openPopover(check = false) {
    if (!this.popover) {
      this.popover = true
      this.checked = false
      this.error = ''
    }
    await this.loadStatus()
    if (check) await this.check()
  }

  closePopover() {
    this.popover = false
  }

  private async loadStatus() {
    try {
      this.status = await App.UpdateStatus()
    } catch (err) {
      this.error = errorText(err)
    }
  }

  async check() {
    if (this.checking || !this.status || this.status.disabled) return
    this.checking = true
    this.error = ''
    try {
      const s = await App.CheckForUpdates()
      this.status = s
      this.checked = true
      // The answer is in the popover; the chip follows it, the toast not.
      this.notice = s.available
      if (!s.available) this.toast = false
    } catch (err) {
      this.error = checkErrors[errorCode(err)] ?? errorText(err)
      // An offline check keeps the earlier time; show what Go kept.
      await this.loadStatus()
    } finally {
      this.checking = false
    }
  }

  open() {
    const n = this.notice
    if (!n) return
    this.toast = false
    this.popover = false
    void attempt(() => Browser.OpenURL(n.url))
  }

  dismiss() {
    const n = this.notice
    this.toast = false
    this.popover = false
    if (!n) return
    this.notice = { ...n, dismissed: true }
    void attempt(() => App.DismissUpdate(n.version))
  }
}

export const update = new Update()
