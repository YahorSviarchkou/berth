import { Events } from '@wailsio/runtime'
import { FilesDropped } from '../../bindings/events'
import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { Opened } from '../../bindings/github.com/YahorSviarchkou/berth'
import type { App as AppModel, Info } from '../../bindings/github.com/YahorSviarchkou/berth/internal/apps'
import type { Project } from '../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
import type { Container, ProjectResources } from '../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
import { docker } from './docker.svelte'
import { href, router } from './router.svelte'
import { scenarios, type AppAction } from './scenarios.svelte'
import { confirm, errorText, toasts } from './ui.svelte'

// What the run form edits: a new app from Open…, or a saved one.
export type RunFormState = { app: AppModel; info: Info | null; isNew: boolean }

// What the remove dialog of an app shows. forget also deletes the run
// settings: Remove on the Projects screen does, the Containers menu not.
export type RemoveAppState = { app: AppModel; res: ProjectResources; forget: boolean }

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
  apps: AppModel[] = $state.raw([])
  loaded = $state(false)
  error = $state('')
  opening = $state(false)

  form: RunFormState | null = $state.raw(null)
  removing: RemoveAppState | null = $state.raw(null)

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

  appById(id: string): AppModel | undefined {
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

  // The containers of a project, from the containers list.
  containersOf(name: string): Container[] {
    return docker.containers.filter((c) => c.labels?.['com.docker.compose.project'] === name)
  }

  // Goes to Containers with the project's group in view.
  showInContainers(name: string) {
    router.go(href.containers)
    setTimeout(() => {
      document.querySelector(`[data-group="${CSS.escape(name)}"]`)?.scrollIntoView({ block: 'start' })
    }, 100)
  }

  async open(): Promise<Opened | null> {
    return this.opened(() => App.OpenFile())
  }

  async openPath(path: string): Promise<Opened | null> {
    return this.opened(() => App.OpenPath(path))
  }

  private async opened(call: () => Promise<Opened>): Promise<Opened | null> {
    if (this.opening) return null
    this.opening = true
    try {
      const o = await call()
      if (o.kind === 'compose') {
        await this.load()
        toasts.show(`${o.project.name} is on the Projects screen`)
        if (router.route.name !== 'projects') router.go(href.projects)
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

  // Opens the remove dialog, or for an app with nothing on Docker that is
  // forgotten, a plain confirmation.
  async askRemove(app: AppModel, forget: boolean) {
    let res: ProjectResources
    try {
      res = await App.ProjectResources(app.name)
    } catch (err) {
      toasts.error(err)
      return
    }
    const nothing = (res.containers ?? []).length + (res.networks ?? []).length + (res.volumes ?? []).length === 0
    if (forget && nothing) {
      const ok = await confirm.ask({
        title: 'Delete app?',
        message: 'Its run settings are deleted from Berth. Nothing of it is on Docker; the Dockerfile stays.',
        items: [app.name],
        confirmLabel: 'Delete',
      })
      if (!ok) return
      try {
        await App.DeleteApp(app.id)
      } catch (err) {
        toasts.error(err)
      }
      await this.load()
      return
    }
    this.removing = { app, res, forget }
  }

  // Closes the remove dialog and removes what it confirmed, if anything.
  async closeRemove(choice: { removeImage: boolean; volumeNames: string[] } | null) {
    const state = this.removing
    this.removing = null
    if (!state || !choice) return
    const { app, forget } = state
    await scenarios.launch(app.name, app.name, 'app-remove', () =>
      App.RemoveApp(app.id, choice.removeImage, choice.volumeNames, forget),
    )
  }
}

export const projects = new Projects()
