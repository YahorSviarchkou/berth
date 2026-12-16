export const tabs = ['logs', 'env', 'mounts', 'access'] as const
export type Tab = (typeof tabs)[number]

export type Route =
  | { name: 'containers' }
  | { name: 'container'; id: string; tab: Tab }
  | { name: 'images' }
  | { name: 'volumes' }
  | { name: 'projects' }

export function parse(hash: string): Route {
  const parts = hash.replace(/^#\/?/, '').split('/').filter(Boolean).map(decodeURIComponent)
  switch (parts[0]) {
    case 'images':
      return { name: 'images' }
    case 'volumes':
      return { name: 'volumes' }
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
