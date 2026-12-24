import { Events } from '@wailsio/runtime'
import { FilesDropped } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { App as AppModel, Info } from '../../bindings/github.com/YahorSviarchkou/berth/internal/apps'
import type { Project } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Container } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import type { AppResources, AppView, Opened } from '../../bindings/github.com/YahorSviarchkou/berth/internal/scenarios'
import { composeProject } from './containers'
import { docker } from './docker.svelte'
import { href, router } from './router.svelte'
import { scenarios, type AppAction } from './scenarios.svelte'
import type { RemoveProjectChoice } from './components/RemoveProjectDialog.svelte'
import { confirm, errorCode, errorText, toasts } from './ui.svelte'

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

// a has every compose file of b.
function hasFilesOf(a: Project, b: Project): boolean {
  return (b.configFiles ?? []).every((f) => a.configFiles?.includes(f))
}

class Projects {
  apps: AppView[] = $state.raw([])
  // Compose projects opened with Open…; Berth keeps them until the user
  // removes them.
  openedProjects: Project[] = $state.raw([])
  loaded = $state(false)
  error = $state('')
  opening = $state(false)

  form: RunFormState | null = $state.raw(null)
  removing: RemoveAppState | null = $state.raw(null)
  // The group Containers scrolls to once it is on screen; it clears it.
  scrollTo: string | null = $state(null)
  // The compose project the Projects screen brings into view, once.
  reveal: string | null = $state(null)
  // A compose project dropped onto the open scenario editor; it takes it.
  offered: Project | null = $state.raw(null)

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
      const [apps, opened] = await Promise.all([App.Apps(), App.OpenedProjects()])
      this.apps = apps ?? []
      this.openedProjects = opened ?? []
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

  isOpened(name: string): boolean {
    return this.openedProjects.some((p) => p.name === name)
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
    // The opened files are what the user chose; Docker's list wins when it
    // has them too, as after an up with an override file added since.
    for (const p of this.openedProjects) {
      const known = byName.get(p.name)
      if (!apps.has(p.name) && !(known && hasFilesOf(known, p))) byName.set(p.name, p)
    }
    // A scenario names its project's files even while nothing of it runs.
    for (const s of scenarios.items) if (!byName.get(s.project.name)?.configFiles?.length) byName.set(s.project.name, s.project)
    return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name))
  }

  // The compose projects the Projects screen lists: those opened with Open…
  // and those with scenarios. The rest, only seen on Docker, are picked in
  // the scenario editor; Up all for them is on Containers.
  get listed(): Project[] {
    return this.compose.filter((p) => this.isOpened(p.name) || scenarios.of(p.name).length > 0)
  }

  // The containers of a project, from the containers list.
  containersOf(name: string): Container[] {
    return docker.containers.filter((c) => composeProject(c.labels) === name)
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
        if (scenarios.editing) {
          // Dropped onto an open scenario editor: it takes the project.
          this.offered = o.project
          return o
        }
        await this.keep(o.project)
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

  // Keeps an opened compose project and shows its card. Compose tells
  // projects apart by name only, so other files under a known name take the
  // project over, which the user confirms.
  private async keep(p: Project) {
    const known = this.compose.find((k) => k.name === p.name)
    if (known && !hasFilesOf(known, p) && !hasFilesOf(p, known)) {
      const there = this.containersOf(p.name).length > 0 ? ' With the opened one, Up all recreates its containers.' : ''
      const own = scenarios.of(p.name).length > 0 ? ' Its scenarios keep the files they were saved with.' : ''
      const ok = await confirm.ask({
        title: `Use this file for ${p.name}?`,
        message: `Compose tells projects apart by name, and Berth knows ${p.name} from another file.${there}${own}`,
        items: [`Now: ${(known.configFiles ?? []).join(', ')}`, `Opened: ${(p.configFiles ?? []).join(', ')}`],
        confirmLabel: 'Use this file',
        tone: 'primary',
      })
      if (!ok) return
    }
    await App.KeepProject(p)
    await this.load()
    if (router.route.name !== 'projects') router.go(href.projects)
    this.reveal = p.name
    toasts.show(`Opened ${p.name}`)
  }

  // Remove from Projects: forgets an opened project, and its scenarios with
  // it, since they alone would keep it listed.
  async forget(p: Project) {
    const list = scenarios.of(p.name)
    const own = list.length === 0 ? '' : list.length === 1 ? ' and deletes its scenario' : ` and deletes its ${list.length} scenarios`
    const ok = await confirm.ask({
      title: `Remove ${p.name} from Projects?`,
      message: `Berth forgets the project${own}. Its containers and compose files are not touched; Open… brings the project back.`,
      items: list.length > 0 ? list.map((s) => s.name) : p.configFiles?.length ? p.configFiles : [p.workingDir],
      confirmLabel: 'Remove',
    })
    if (!ok) return
    try {
      await App.ForgetProject(
        p.name,
        list.map((s) => s.id),
      )
      toasts.show(`Removed ${p.name} from Projects`)
    } catch (err) {
      toasts.error(err)
    }
    await Promise.all([this.load(), scenarios.load()])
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
    await scenarios.launch(app.name, app.name, action, () => App.RunApp(app.id, action), (err) => {
      switch (errorCode(err)) {
        case 'env-file-missing':
          // The linked file moved or was deleted: the run settings change
          // or remove it.
          void this.askEnvFile(app, errorText(err))
          return true
        case 'not-built':
          void this.askBuild(app)
          return true
        default:
          return false
      }
    })
  }

  private async askEnvFile(app: AppModel, text: string) {
    const ok = await confirm.ask({
      title: `${app.name} cannot run`,
      message: 'Its env file is not there any more. Choose another one or remove it in the run settings.',
      items: [app.envFilePath],
      warning: text,
      confirmLabel: 'Edit run settings…',
      tone: 'primary',
    })
    if (ok) await this.edit(app)
  }

  // Run: the container from the image that is there, without building. An
  // image that is gone offers Build & Run instead (run, 'not-built').
  async runImage(app: AppModel) {
    await this.run(app, 'app-run')
  }

  private async askBuild(app: AppModel) {
    const ok = await confirm.ask({
      title: `${app.name} is not built`,
      message: `The image ${app.name}-app is not there any more. Build it and run the container?`,
      items: [],
      confirmLabel: 'Build & Run',
      tone: 'primary',
    })
    if (ok) await this.run(app, 'app-up')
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
