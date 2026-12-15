<script lang="ts">
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type { Mount } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
  import Icon from '../../lib/components/Icon.svelte'
  import { href } from '../../lib/router.svelte'
  import { attempt } from '../../lib/ui.svelte'

  let { mounts, tmpfs }: { mounts: Mount[]; tmpfs: string[] } = $props()

  const badge: Record<string, string> = { bind: 'blue', volume: 'purple', tmpfs: 'grey' }

  // HostConfig.Tmpfs entries may carry options after the path ("/run:rw,size=64m").
  const tmpfsRows = $derived(
    tmpfs.map((t) => {
      const [path, options = ''] = t.split(':', 2)
      return { path, readOnly: options.split(',').includes('ro') }
    }),
  )
</script>

<div class="scroll-x">
  <table class="t">
    <thead>
      <tr>
        <th scope="col" style:width="10%">Type</th>
        <th scope="col" style:width="38%">Source on host</th>
        <th scope="col" style:width="24%">Path in container</th>
        <th scope="col" style:width="12%">Access</th>
        <th scope="col" style:width="16%" class="right">Actions</th>
      </tr>
    </thead>
    <tbody>
      {#each mounts as m, i (`${i}:${m.destination}`)}
        <tr>
          <td><span class="badge {badge[m.type] ?? 'grey'}">{m.type}</span></td>
          <td class="mono wrap">
            {#if m.type === 'volume'}
              <a href={href.volumes}>{m.name}</a>
            {:else if m.type === 'tmpfs'}
              <span class="muted sans">in memory</span>
            {:else}
              {m.source}
            {/if}
          </td>
          <td class="mono wrap">{m.destination}</td>
          <td class:muted={m.readOnly}>{m.readOnly ? 'read-only' : 'read-write'}</td>
          <td class="right">
            {#if m.type === 'bind' && m.source}
              <button class="btn small" onclick={() => attempt(() => App.OpenFolder(m.source))}>
                <Icon name="folder" size={14} />Open folder
              </button>
            {/if}
          </td>
        </tr>
      {/each}
      {#each tmpfsRows as t, i (`tmpfs${i}:${t.path}`)}
        <tr>
          <td><span class="badge grey">tmpfs</span></td>
          <td class="muted">in memory</td>
          <td class="mono wrap">{t.path}</td>
          <td class:muted={t.readOnly}>{t.readOnly ? 'read-only' : 'read-write'}</td>
          <td></td>
        </tr>
      {/each}
      {#if mounts.length === 0 && tmpfsRows.length === 0}
        <tr><td colspan="5" class="empty">No mounts.</td></tr>
      {/if}
    </tbody>
  </table>
</div>

<style>
  .scroll-x {
    overflow-x: auto;
  }

  .t {
    min-width: 640px;
  }

  .t td {
    padding: 9px 12px;
  }

  .wrap {
    overflow-wrap: anywhere;
  }

  .sans {
    font-family: var(--font-sans);
  }
</style>
