<!--
  The winter look of the header, which is its containing block: a hat on the
  ring of the logo's anchor, and the snow scene behind the content. Only the
  hat, the tree, the snowman and the drifts take the pointer.
-->
<script lang="ts">
  import { untrack } from 'svelte'
  import { prefersReducedMotion } from 'svelte/motion'
  import { devicePixelRatio } from 'svelte/reactivity/window'
  import { docker } from '../docker.svelte'
  import { SnowScene, sleighHalf, type Layout } from '../snowscene'
  import { winter } from '../winter.svelte'

  // How long flakes set out, in s; the last ones take about 3 s to land.
  const longShower = 6
  const shortShower = 3
  const awayForShower = 30 * 60 * 1000

  let root: HTMLDivElement | undefined = $state()
  let canvas: HTMLCanvasElement | undefined = $state()
  let scene: SnowScene | null = $state.raw(null)
  let layout: Layout | null = $state.raw(null)
  let logo = $state.raw({ x: 0, y: 0 })
  let man: number | null = $state(null)

  let focused = $state(document.hasFocus())
  let pageShown = $state(!document.hidden)
  const shown = $derived(docker.visible && pageShown)
  let hiddenAt = 0

  $effect(() => {
    if (!canvas || !root) return
    const made = new SnowScene(canvas, winter.snow, (x) => (man = x))
    const observer = new ResizeObserver(measure)
    for (const el of root.parentElement!.children) observer.observe(el)
    scene = winter.scene = made
    return () => {
      observer.disconnect()
      made.dispose()
      scene = winter.scene = null
    }
  })

  $effect(() => {
    void devicePixelRatio.current
    if (scene) untrack(measure)
  })
  $effect(() => scene?.setStill(prefersReducedMotion.current))
  $effect(() => scene?.setActive(shown && focused))

  $effect(() => {
    if (!scene) return
    if (!shown) {
      hiddenAt = Date.now()
      return
    }
    const longAway = hiddenAt > 0 && Date.now() - hiddenAt >= awayForShower
    if (!winter.greeted || longAway) scene.shower(longShower)
    winter.greeted = true
    hiddenAt = 0
  })

  // The parts of the header's width that no box covers, by `margin` px.
  function free(boxes: DOMRect[], margin: number): [number, number][] {
    const { left, width } = root!.getBoundingClientRect()
    const parts: [number, number][] = []
    let from = margin
    for (const b of boxes.toSorted((a, b) => a.left - b.left)) {
      if (b.left - left - margin > from) parts.push([from, b.left - left - margin])
      from = Math.max(from, b.right - left + margin)
    }
    if (width - margin > from) parts.push([from, width - margin])
    return parts
  }

  // Finds the room between the header's contents, also when they wrap.
  function measure() {
    if (!root || !scene) return
    const { left: x, top: y, width, height, bottom } = root.getBoundingClientRect()
    const header = root.parentElement!
    // Whatever stands where the tree and the drifts would.
    const others = [...header.children].filter((el) => el !== root).map((el) => el.getBoundingClientRect())
    const ground = free(others.filter((r) => r.bottom > bottom - 40), 12)
    const [left, right] = ground.reduce((a, b) => (b[1] - b[0] > a[1] - a[0] ? b : a), [0, 0])

    const mark = header.querySelector('.brand svg')!.getBoundingClientRect()
    logo = { x: mark.left - x, y: mark.top - y }
    const tabs = header.querySelector('nav')!.getBoundingClientRect()
    const words = [...header.querySelectorAll('.brand > *, nav a, .bell > button')].map((el) => {
      if (el.tagName !== 'A') return el.getBoundingClientRect()
      const text = document.createRange()
      text.selectNodeContents(el)
      return text.getBoundingClientRect()
    })
    const now: Layout = {
      width,
      height,
      ratio: window.devicePixelRatio,
      left,
      right,
      // The sleigh goes first where the room gets small.
      tree: right - left > 200 ? right - 34 : null,
      sleigh: right - left > 330 ? left + sleighHalf + 5 : null,
      ice: tabs.bottom > bottom - 10 ? [logo.x, left + 40] : null,
      gaps: free(words, 5),
    }
    layout = now
    scene.setLayout(now)
  }

  function at(e: PointerEvent): number {
    return e.clientX - root!.getBoundingClientRect().left
  }

  function onpointerdown(e: PointerEvent & { currentTarget: HTMLElement }) {
    if (e.button !== 0) return
    e.currentTarget.setPointerCapture(e.pointerId)
    scene?.press(at(e), e.timeStamp)
  }
</script>

<svelte:window onfocus={() => (focused = true)} onblur={() => (focused = false)} />
<svelte:document onvisibilitychange={() => (pageShown = !document.hidden)} />

{#if winter.on}
  <!-- An extra for the pointer alone; a press keeps the focus where it is. -->
  <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
  <div class="winter" aria-hidden="true" bind:this={root} onmousedown={(e) => e.preventDefault()}>
    <canvas bind:this={canvas}></canvas>
    {#if layout}
      {@const open = layout.sleigh === null ? layout.left : layout.sleigh + sleighHalf}
      <div
        class="drifts"
        style:left="{open}px"
        style:width="{layout.right - open}px"
        {onpointerdown}
        onpointermove={(e) => scene?.drag(at(e), e.timeStamp)}
        onlostpointercapture={() => scene?.release()}
      ></div>
      {#if layout.tree !== null}
        <div class="tree" style:left="{layout.tree - 12}px" onclick={() => scene?.shake()}></div>
      {/if}
      {#if man !== null}
        <div class="man" style:left="{man - 8}px" onclick={() => scene?.topple()}></div>
      {/if}
      <!-- On the logo's own 24 grid. -->
      <svg
        class="hat"
        style:left="{logo.x}px"
        style:top="{logo.y}px"
        viewBox="0 0 24 24"
      >
        <g transform="translate(0 -.6) rotate(-12 12 2) translate(12 2) scale(1.3) translate(-12 -2)">
          <path class="cloth" d="M7.7 1C8.6-3 10.8-7.2 13.6-7.2c2.4 0 4.6 1.6 5.4 5.2L15.6-3.4c.5 1.4.7 2.8.7 4.4z" />
          <path class="fur" d="M7.4 1.6h9.2" />
          <circle class="fur" cx="19.2" cy="-1.2" r=".4" />
        </g>
      </svg>
      <!-- Around the whole hat, which is small and reaches out of its svg. -->
      <div
        class="hat-area"
        style:left="{logo.x - 7}px"
        style:top="{logo.y - 15}px"
        onclick={() => scene?.shower(shortShower)}
      ></div>
    {/if}
  </div>
{/if}

<style>
  .winter {
    position: absolute;
    inset: 0;
    pointer-events: none;
    user-select: none;
  }

  canvas {
    position: absolute;
    width: 100%;
    height: 100%;
  }

  .drifts,
  .tree,
  .man {
    position: absolute;
    bottom: 0;
    pointer-events: auto;
    touch-action: none;
  }

  /* As high as a heap. */
  .drifts {
    height: 30px;
    cursor: grab;
  }

  .drifts:active {
    cursor: grabbing;
  }

  .tree {
    bottom: 8px;
    width: 24px;
    height: 29px;
    cursor: pointer;
  }

  .man {
    bottom: 6px;
    width: 16px;
    height: 40px;
    cursor: pointer;
  }

  /* Laid over the logo, so it takes no room. */
  .hat {
    position: absolute;
    z-index: 1;
    width: 22px;
    height: 22px;
    overflow: visible;
  }

  .hat-area {
    position: absolute;
    z-index: 1;
    width: 40px;
    height: 26px;
    pointer-events: auto;
    cursor: pointer;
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
</style>
