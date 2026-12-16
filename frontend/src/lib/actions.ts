import { App } from '../../bindings/github.com/YahorSviarchkou/berth'
import { isStopped } from './containers'
import { attempt, confirm } from './ui.svelte'

type Target = { id: string; name: string; state: string }

export async function removeContainer(c: Target): Promise<boolean> {
  const running = !isStopped(c.state)
  const ok = await confirm.ask({
    title: 'Remove container?',
    message: running
      ? 'This container is running. Removing it stops it first and deletes it with its writable layer. Named volumes are kept.'
      : 'The container and its writable layer are deleted. Named volumes are kept.',
    items: [c.name],
    acknowledge: running ? 'Stop and remove the running container (force)' : undefined,
    confirmLabel: 'Remove',
  })
  if (!ok) return false
  return attempt(() => App.RemoveContainer(c.id, running))
}

export async function removeStopped(list: Target[]): Promise<boolean> {
  const stopped = list.filter((c) => isStopped(c.state))
  if (stopped.length === 0) return false
  const ok = await confirm.ask({
    title: `Remove ${stopped.length} stopped ${stopped.length === 1 ? 'container' : 'containers'}?`,
    message: 'These containers and their writable layers are deleted. Named volumes are kept.',
    items: stopped.map((c) => c.name),
    confirmLabel: 'Remove stopped',
  })
  if (!ok) return false
  return attempt(() => App.RemoveContainers(stopped.map((c) => c.id)))
}
