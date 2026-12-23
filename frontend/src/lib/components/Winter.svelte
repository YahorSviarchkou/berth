<!--
  The winter look of the header, which is its containing block: a hat on the
  ring of the logo's anchor and sparse snow behind the content.

  Any running CSS animation, even a stepped one, makes the WebView draw at
  the screen's refresh rate, which costs a good part of a core. So the snow
  falls only for the first seconds after the window is shown; then every
  flake rests where it is, at no cost.
-->
<script lang="ts">
  import { docker } from '../docker.svelte'
  import { winter } from '../winter.svelte'

  // Fixed positions: x across the header, size and drift in px, the fall
  // through the header in s, the seconds of it already behind at the start,
  // and those until the flake rests. The first ones fall between the words of
  // the navigation, the others in the empty middle, short of the header's
  // right end.
  const middle = (part: number) => `calc(460px + (100% - 540px) * ${part})`
  const flakes = [
    { x: '96px', size: 2.5, drift: 5, fall: 19, done: 3, rest: 13 },
    { x: '200px', size: 2, drift: 3, fall: 23, done: 16, rest: 14 },
    { x: '271px', size: 2, drift: -3, fall: 20, done: 8, rest: 19 },
    { x: '346px', size: 2.5, drift: 3, fall: 24, done: 22, rest: 16 },
    { x: middle(0), size: 3, drift: 8, fall: 17, done: 9, rest: 18 },
    { x: middle(0.09), size: 2.5, drift: -6, fall: 22, done: 1, rest: 13 },
    { x: middle(0.2), size: 2, drift: 10, fall: 20, done: 16, rest: 20 },
    { x: middle(0.28), size: 3.5, drift: 6, fall: 16, done: 5, rest: 15 },
    { x: middle(0.4), size: 2.5, drift: -8, fall: 24, done: 15, rest: 17 },
    { x: middle(0.49), size: 4, drift: 8, fall: 14, done: 2, rest: 19 },
    { x: middle(0.6), size: 2, drift: 7, fall: 21, done: 9, rest: 16 },
    { x: middle(0.71), size: 3.5, drift: -7, fall: 17, done: 15, rest: 16 },
    { x: middle(0.8), size: 2.5, drift: 9, fall: 23, done: 8, rest: 20 },
    { x: middle(0.91), size: 3, drift: 6, fall: 18, done: 12, rest: 18 },
    { x: middle(1), size: 2.5, drift: -9, fall: 20, done: 8, rest: 18 },
  ]

  // All flakes move at the same moments, half a pixel at a time at most: it
  // looks like a smooth fall for about a third of its cost.
  const stepsPerSecond = 8

  let focused = $state(document.hasFocus())
  let pageShown = $state(!document.hidden)

  const shown = $derived(docker.visible && pageShown)
</script>

<svelte:window onfocus={() => (focused = true)} onblur={() => (focused = false)} />
<svelte:document onvisibilitychange={() => (pageShown = !document.hidden)} />

<!-- Mounted with the window shown, so each time it opens the snow falls anew. -->
{#if winter.on && shown}
  <div class="snow" class:falling={focused} aria-hidden="true">
    {#each flakes as f (f.x)}
      <i
        style:left={f.x}
        style:width="{f.size}px"
        style:height="{f.size}px"
        style:opacity={0.2 + f.size * 0.08}
        style:--drift="{f.drift}px"
        style:animation-duration="{f.fall}s"
        style:animation-timing-function="steps({f.fall * stepsPerSecond})"
        style:animation-delay="{-f.done}s"
        style:animation-iteration-count={(f.done + f.rest) / f.fall}
      ></i>
    {/each}
  </div>
{/if}
{#if winter.on}
  <!-- On the logo's own 24 grid. -->
  <svg class="hat" viewBox="0 0 24 24" aria-hidden="true">
    <g transform="rotate(-12 12 2)">
      <path class="cloth" d="M7.7 1C8.6-3 10.8-7.2 13.6-7.2c2.4 0 4.6 1.6 5.4 5.2L15.6-3.4c.5 1.4.7 2.8.7 4.4z" />
      <path class="fur" d="M7.4 1.6h9.2" />
      <circle class="ball" cx="19.2" cy="-1.2" r="1.7" />
    </g>
  </svg>
{/if}

<style>
  .snow {
    position: absolute;
    inset: 0;
    overflow: hidden;
    pointer-events: none;
  }

  i {
    position: absolute;
    top: 0;
    border-radius: 50%;
    background: #dbe7f5;
    animation: fall both paused;
  }

  .falling i {
    animation-play-state: running;
  }

  @keyframes fall {
    from {
      transform: translate(0, -5px);
    }
    to {
      transform: translate(var(--drift), 54px);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .snow {
      display: none;
    }
  }

  /* Laid over the logo, so it takes no room. */
  .hat {
    position: absolute;
    left: 20px;
    top: calc(50% - 11px);
    z-index: 1;
    width: 22px;
    height: 22px;
    overflow: visible;
    pointer-events: none;
  }

  .cloth {
    fill: #e5534b;
  }

  .fur {
    fill: none;
    stroke: #f0f3f6;
    stroke-width: 2.6;
    stroke-linecap: round;
  }

  .ball {
    fill: #f0f3f6;
  }
</style>
