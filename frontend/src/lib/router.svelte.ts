export const tabs = ['logs', 'env', 'mounts', 'access'] as const
export type Tab = (typeof tabs)[number]

// The screen the logs of a project were opened from, which Back leads to.
export type ProjectLogsFrom = 'containers' | 'projects'

export type Route =
  | { name: 'containers' }
  | { name: 'container'; id: string; tab: Tab }
  | { name: 'images' }
  | { name: 'volumes' }
  | { name: 'projects' }
  | { name: 'projectLogs'; project: string; from: ProjectLogsFrom }

export function parse(hash: string): Route {
  const parts = hash.replace(/^#\/?/, '').split('/').filter(Boolean).map(decodeURIComponent)
  switch (parts[0]) {
    case 'images':
      return { name: 'images' }
    case 'volumes':
      return { name: 'volumes' }
    case 'project-logs':
      if (parts[2]) return { name: 'projectLogs', project: parts[2], from: parts[1] === 'projects' ? 'projects' : 'containers' }
      return { name: 'containers' }
    // The screen was called Scenarios before it also held Dockerfile apps.
    case 'projects':
    case 'scenarios':
      return { name: 'projects' }
    case 'containers':
      if (parts[1]) {
        const tab = (tabs as readonly string[]).includes(parts[2]) ? (parts[2] as Tab) : 'logs'
        return { name: 'container', id: parts[1], tab }
      }
      return { name: 'containers' }
    default:
      return { name: 'containers' }
  }
}

export const href = {
  containers: '#/containers',
  images: '#/images',
  volumes: '#/volumes',
  projects: '#/projects',
  container: (id: string, tab: Tab = 'logs') => `#/containers/${encodeURIComponent(id)}/${tab}`,
  projectLogs: (project: string, from: ProjectLogsFrom) => `#/project-logs/${from}/${encodeURIComponent(project)}`,
}

class Router {
  route: Route = $state(parse(location.hash))

  constructor() {
    window.addEventListener('hashchange', () => {
      this.route = parse(location.hash)
    })
  }

  go(hash: string) {
    location.hash = hash
  }
}

export const router = new Router()
