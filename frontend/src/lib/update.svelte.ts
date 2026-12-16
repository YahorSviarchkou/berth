import { Browser, Events } from '@wailsio/runtime'
import { UpdateAvailable } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { Notice } from '../../bindings/github.com/YahorSviarchkou/berth/internal/update'
import { attempt } from './ui.svelte'

// A newer Berth release, found once per start by Go. The footer chip shows
// while one exists; the toast shows once per start until it is dismissed
// for that version.
class Update {
  notice: Notice | null = $state(null)
  toast = $state(false)
  private started = false

  start() {
    if (this.started) return
    this.started = true
    Events.On(UpdateAvailable, (ev) => this.set(ev.data))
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

  open() {
    const n = this.notice
    if (!n) return
    this.toast = false
    void attempt(() => Browser.OpenURL(n.url))
  }

  dismiss() {
    const n = this.notice
    this.toast = false
    if (n) void attempt(() => App.DismissUpdate(n.version))
  }
}

export const update = new Update()
