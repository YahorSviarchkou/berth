<script lang="ts">
  import { Browser } from '@wailsio/runtime'
  import type { PublishedPort } from '../containers'
  import { attempt } from '../ui.svelte'

  let { ports }: { ports: PublishedPort[] } = $props()

  function open(e: MouseEvent, port: number) {
    e.preventDefault()
    void attempt(() => Browser.OpenURL(`http://localhost:${port}`))
  }
</script>

{#each ports as p, i (p.text)}{#if i > 0}{', '}{/if}{#if p.tcp}<a
      href="http://localhost:{p.publicPort}"
      title="Open http://localhost:{p.publicPort} in the browser"
      onclick={(e) => open(e, p.publicPort)}>{p.text}</a
    >{:else}{p.text}{/if}{/each}
