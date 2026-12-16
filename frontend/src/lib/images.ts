import type { ImageView } from '../../bindings/github.com/YahorSviarchkou/berth'
import { shortId } from './format'

const dockerHub = new Set(['docker.io', 'index.docker.io', 'registry-1.docker.io', ''])

// The badge for a registry host, the Host of an image Source from Go.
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

export function isUntagged(img: ImageView): boolean {
  return !img.repository || img.repository === '<none>'
}

// Every real tag of the image; untagged images list "<none>:<none>" or nothing.
export function imageTags(img: ImageView): string[] {
  return (img.repoTags ?? []).filter((t) => t !== '<none>:<none>')
}

// What a confirmation lists for the image: each tag removal untags, so name them all.
export function removalItems(img: ImageView): string[] {
  const tags = imageTags(img)
  return tags.length > 0 ? tags : [shortId(img.id)]
}
