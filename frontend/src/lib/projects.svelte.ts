import { Events } from '@wailsio/runtime'
import { FilesDropped } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { App as AppModel, Info } from '../../bindings/github.com/YahorSviarchkou/berth/internal/apps'
import type { Project } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Container } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import type { AppResources, AppView, Opened } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
import { docker } from './docker.svelte'
import { href, router } from './router.svelte'
import { scenarios, type AppAction } from './scenarios.svelte'
import type { RemoveProjectChoice } from './components/RemoveProjectDialog.svelte'
import { confirm, errorText, toasts } from './ui.svelte'

// What the run form edits: a new app from Open…, or a saved one.
export type RunFormState = { app: AppModel; info: Info | null; isNew: boolean }

// What the remove dialog of an app shows. forget also deletes the run
// settings: Remove on the Projects screen does, the Containers menu not.
export type RemoveAppState = { app: AppModel; res: AppResources; forget: boolean }

// A compose project name as compose makes one: lowercase, a-z 0-9 _ -,
// not starting with _ or -. Mirrors apps.NormalizeName in Go.
export function normalizeName(s: string): string {
  return s
    .toLowerCase()
    .replace(/[^a-z0-9_-]/g, '')
    .replace(/^[_-]+/, '')
}

class Projects {
  // Compose projects opened with Open…; they stay while nothing of them runs.
  known: Project[] = $state.raw([])
  apps: AppView[] = $state.raw([])
  loaded = $state(false)
  error = $state('')
  opening = $state(false)

  form: RunFormState | null = $state.raw(null)
  removing: RemoveAppState | null = $state.raw(null)
  // The group Containers scrolls to once it is on screen; it clears it.
  scrollTo: string | null = $state(null)

  private started = false

  start() {
    if (this.started) return
    this.started = true
    Events.On(FilesDropped, (ev) => {
      const files = ev.data ?? []
      if (files.length > 1) toasts.show('Drop one file at a time: opened the first')
      if (files.length > 0) void this.openPath(files[0])
    })
    // An app run changes the app: a build records its time, a remove may
    // delete it. A run whose start has not returned yet has no action.
    scenarios.onDone((run) => {
      if (!run.project || run.action.startsWith('app-')) void this.load()
    })
    void this.load()
  }

  async load() {
    try {
      const [known, apps] = await Promise.all([App.KnownProjects(), App.Apps()])
      this.known = known ?? []
      this.apps = apps ?? []
      this.error = ''
    } catch (err) {
      this.error = errorText(err)
    } finally {
      this.loaded = true
    }
  }

  appById(id: string): AppView | undefined {
    return this.apps.find((a) => a.id === id)
  }

  isKnown(name: string): boolean {
    return this.known.some((p) => p.name === name)
  }

  // Compose projects Berth can bring up: those with containers, those
  // opened with Open… and those with scenarios. Dockerfile apps are not
  // among them.
  get compose(): Project[] {
    const apps = new Set(this.apps.map((a) => a.name))
    const byName = new Map<string, Project>()
    for (const g of docker.groups.items) {
      if (!g.standalone && !g.app && !apps.has(g.project.name)) byName.set(g.project.name, g.project)
    }
    // An opened project names its files even while nothing of it runs.
    for (const p of this.known) if (!byName.get(p.name)?.configFiles?.length) byName.set(p.name, p)
    for (const s of scenarios.items) if (!byName.has(s.project.name)) byName.set(s.project.name, s.project)
    return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name))
  }

  // The compose projects the Projects screen lists: those with scenarios.
  // The rest are picked in the scenario editor; Up all for them is on
  // Containers.
  // TODO(discuss): a project opened with Open… that has no scenario (never
  // had one, or its last was deleted) is not listed, so its ⋯ → Remove from
  // Projects is out of reach and it stays in the editor's list. Offer
  // forgetting it in the editor, or forget it with its last scenario?
  get listed(): Project[] {
    return this.compose.filter((p) => scenarios.of(p.name).length > 0)
  }

  // The containers of a project, from the containers list.
  containersOf(name: string): Container[] {
    return docker.containers.filter((c) => c.labels?.['com.docker.compose.project'] === name)
  }

  // Goes to Containers, which brings the project's group into view.
  showInContainers(name: string) {
    this.scrollTo = name
    router.go(href.containers)
  }

  async open(): Promise<Opened | null> {
    return this.opened(() => App.OpenFile(), true)
  }

  // Open… of the scenario editor: compose files only, and the editor takes
  // the project itself.
  async openCompose(): Promise<Opened | null> {
    return this.opened(() => App.OpenComposeFile(), false)
  }

  async openPath(path: string): Promise<Opened | null> {
    return this.opened(() => App.OpenPath(path), true)
  }

  private async opened(call: () => Promise<Opened>, start: boolean): Promise<Opened | null> {
    if (this.opening) return null
    this.opening = true
    try {
      const o = await call()
      if (o.kind === 'compose') {
        await this.load()
        if (!start) return o
        if (router.route.name !== 'projects') router.go(href.projects)
        // A project without scenarios is not listed: New scenario… with it
        // picked shows it. Cancelled, it stays among the editor's projects.
        if (scenarios.of(o.project.name).length > 0 || scenarios.editing) {
          toasts.show(`Opened ${o.project.name}`)
        } else {
          scenarios.create(o.project)
        }
      } else if (o.kind === 'dockerfile') {
        this.form = { app: o.app, info: o.info, isNew: true }
      }
      return o.kind ? o : null
    } catch (err) {
      toasts.error(err)
      return null
    } finally {
      this.opening = false
    }
  }

  async forget(p: Project) {
    const ok = await confirm.ask({
      title: 'Remove from Projects?',
      message: `Berth forgets the compose file of ${p.name}. Nothing is deleted from Docker; its scenarios and files stay. Open the file again to bring it back.`,
      items: p.configFiles?.length ? p.configFiles : [p.workingDir],
      confirmLabel: 'Remove from Projects',
    })
    if (!ok) return
    try {
      await App.ForgetProject(p.name)
    } catch (err) {
      toasts.error(err)
    }
    await this.load()
  }

  async edit(app: AppModel) {
    let info: Info | null = null
    try {
      info = await App.DockerfileInfo(app.dockerfile)
    } catch (err) {
      // The form still opens, without the Dockerfile's hints.
      toasts.error(err)
    }
    this.form = { app, info, isNew: false }
  }

  // Saves the app, then runs it with action when given. Throws the save
  // error, so the form can show it.
  async save(app: AppModel, action: AppAction | null): Promise<AppModel> {
    const saved = await App.SaveApp(app)
    await this.load()
    if (action) await this.run(saved, action)
    return saved
  }

  async run(app: AppModel, action: AppAction) {
    await scenarios.launch(app.name, app.name, action, () => App.RunApp(app.id, action))
  }

  // Opens the remove dialog with what Docker has of the app. An app with
  // nothing on Docker, not even its image, gets a plain confirmation that
  // forgets it; from Containers there is nothing to remove then.
  async askRemove(app: AppModel, forget: boolean) {
    let res: AppResources
    try {
      res = await App.AppResources(app.id)
    } catch (err) {
      toasts.error(err)
      return
    }
    const onDocker = (res.containers ?? []).length + (res.networks ?? []).length + (res.volumes ?? []).length > 0 || !!res.image
    if (onDocker) {
      this.removing = { app, res, forget }
      return
    }
    if (!forget) {
      toasts.show(`Nothing of ${app.name} is on Docker`)
      return
    }
    const ok = await confirm.ask({
      title: `Remove ${app.name}?`,
      message: 'Its run settings are deleted from Berth. Nothing of it is on Docker; the Dockerfile stays.',
      items: [app.dockerfile],
      confirmLabel: 'Remove',
    })
    if (!ok) return
    try {
      await App.DeleteApp(app.id)
    } catch (err) {
      toasts.error(err)
    }
    await this.load()
  }

  // Closes the remove dialog and removes exactly what it showed and the
  // user kept, if anything.
  async closeRemove(choice: RemoveProjectChoice | null) {
    const state = this.removing
    this.removing = null
    if (!state || !choice) return
    const { app, forget } = state
    await scenarios.launch(app.name, app.name, 'app-remove', () =>
      App.RemoveApp(app.id, {
        containerIds: choice.containerIds,
        networkIds: choice.networkIds,
        volumeNames: choice.volumeNames,
        removeImage: choice.removeImage,
        forget,
      }),
    )
  }
}

export const projects = new Projects()
