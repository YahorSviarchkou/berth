<script lang="ts">
  import { SvelteSet } from 'svelte/reactivity'
  import type { EnvVar } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/docker'
  import Icon from '../../lib/components/Icon.svelte'

  let { env }: { env: EnvVar[] } = $props()

  const revealed = new SvelteSet<string>()

  function toggle(name: string) {
    if (revealed.has(name)) revealed.delete(name)
    else revealed.add(name)
  }
</script>

<div class="tab">
  <div class="note-top">
    Values of variables with PASSWORD, SECRET, TOKEN or KEY in the name are hidden. Click the eye to reveal one.
  </div>
  <div class="scroll-x">
    <table class="t">
      <thead>
        <tr>
          <th scope="col" style:width="38%">Variable</th>
          <th scope="col" style:width="62%">Value</th>
        </tr>
      </thead>
      <tbody>
        {#each env as v, i (`${i}:${v.name}`)}
          <tr>
            <td class="mono name">{v.name}</td>
            <td class="mono value">
              {#if v.secret}
                <span class="secret">
                  {#if revealed.has(v.name)}<span class="shown">{v.value}</span>{:else}<span class="muted">••••••••••</span>{/if}
                  <button
                    class="eye"
                    aria-label={revealed.has(v.name) ? 'Hide value' : 'Reveal value'}
                    title={revealed.has(v.name) ? 'Hide value' : 'Reveal value'}
                    onclick={() => toggle(v.name)}
                  >
                    <Icon name={revealed.has(v.name) ? 'eye-off' : 'eye'} />
                  </button>
                </span>
              {:else}
                {v.value}
              {/if}
            </td>
          </tr>
        {:else}
          <tr><td colspan="2" class="empty">No environment variables.</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>

<style>
  .tab {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .note-top {
    font-size: 12px;
    color: var(--text-muted);
  }

  .scroll-x {
    overflow-x: auto;
  }

  .t {
    min-width: 640px;
  }

  .t td {
    padding: 9px 12px;
  }

  .name,
  .value {
    overflow-wrap: anywhere;
  }

  .secret {
    display: inline-flex;
    align-items: center;
    gap: 10px;
  }

  .shown {
    overflow-wrap: anywhere;
  }

  .eye {
    width: 28px;
    height: 28px;
    flex: none;
    border: 0;
    border-radius: var(--radius-control);
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .eye:hover {
    background: var(--bg-hover);
    color: var(--text-strong);
  }
</style>
