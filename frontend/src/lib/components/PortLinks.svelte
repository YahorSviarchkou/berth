<script lang="ts">
  import { Browser } from '@wailsio/runtime'
  import type { PublishedPort } from '../containers'
  import { attempt } from '../ui.svelte'

  let { ports }: { ports: PublishedPort[] } = $props()

  // Buttons, not links: a middle click on a link would open a webview window.
  function open(port: number) {
    void attempt(() => Browser.OpenURL(`http://localhost:${port}`))
  }
</script>

{#each ports as p, i (p.text)}{#if i > 0}{', '}{/if}{#if p.tcp}<button
      type="button"
      class="port"
      title="Open http://localhost:{p.publicPort} in the browser"
      onclick={() => open(p.publicPort)}>{p.text}</button
    >{:else}{p.text}{/if}{/each}

<style>
  .port {
    padding: 0;
    border: 0;
    background: none;
    color: var(--link);
    font: inherit;
    cursor: pointer;
  }

  .port:hover {
    color: var(--link-hover);
    text-decoration: underline;
  }
</style>
