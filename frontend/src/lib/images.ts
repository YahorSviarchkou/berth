import type { ImageView } from '../../bindings/github.com/YahorSviarchkou/berth'
import { shortId } from './format'

const dockerHub = new Set(['docker.io', 'index.docker.io', 'registry-1.docker.io', ''])

export function registryLabel(host: string): string {
  if (dockerHub.has(host)) return 'Docker Hub'
  if (host === 'ghcr.io') return 'GitHub'
  if (host === 'quay.io') return 'Quay'
  if (host === 'registry.gitlab.com') return 'GitLab'
  if (host === 'mcr.microsoft.com') return 'Microsoft'
  if (host === 'gcr.io' || host.endsWith('.gcr.io') || host.endsWith('-docker.pkg.dev')) return 'Google'
  if (host === 'public.ecr.aws') return 'Amazon ECR Public'
  if (/\.dkr\.ecr\.[^.]+\.amazonaws\.com$/.test(host)) return 'Amazon ECR'
  return host
}

function hasHost(name: string): boolean {
  const first = name.split('/')[0]
  return name.includes('/') && (first.includes('.') || first.includes(':') || first === 'localhost')
}

// The fully qualified name, such as docker.io/library/postgres, from the
// digest when the image has one, else from the repository.
export function fullName(img: ImageView): string {
  const digest = img.repoDigests?.[0]
  let name = digest ? digest.split('@')[0] : img.repository
  if (!name || name === '<none>') return ''
  if (hasHost(name)) return name
  const host = img.source.registry && !dockerHub.has(img.source.registry) ? img.source.registry : 'docker.io'
  if (host === 'docker.io' && !name.includes('/')) name = `library/${name}`
  return `${host}/${name}`
}

export function isUntagged(img: ImageView): boolean {
  return !img.repository || img.repository === '<none>'
}

export function imageLabel(img: ImageView): string {
  if (isUntagged(img)) return shortId(img.id)
  return img.tag && img.tag !== '<none>' ? `${img.repository}:${img.tag}` : img.repository
}
