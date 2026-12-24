<!--
  The dependency graph of a compose project: services in start order from
  left to right, an arrow from each service to the ones that wait for it.
  The layout comes from Go once; container state is joined from the live
  containers list, which reloads on docker:changed, so the view follows a
  compose up as it happens.
-->
<script lang="ts">
  import type { CancellablePromise } from '@wailsio/runtime'
  import { untrack } from 'svelte'
  import { App } from '../../../bindings/github.com/YahorSviarchkou/berth'
  import type { Graph, GraphEdge, GraphNode, Project } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/compose'
  import { stateTone } from '../containers'
  import {
    chainOf,
    conditionCompleted,
    conditionLabel,
    containersByService,
    edgeState,
    fitView,
    keepInView,
    liveOf,
    maxZoom,
    minZoom,
    phaseText,
    replicasText,
    spreadLabels,
    zoomAround,
    type Live,
    type View,
  } from '../depgraph.svelte'
  import { docker } from '../docker.svelte'
  import { href, router } from '../router.svelte'
  import { errorText } from '../ui.svelte'
  import Icon from './Icon.svelte'
  import Spinner from './Spinner.svelte'
  import StatusDot from './StatusDot.svelte'

  let { project, onclose }: { project: Project; onclose: () => void } = $props()

  const nodeW = 184
  const nodeH = 54
  const colGap = 92
  const rowGap = 18
  const pad = 24
  // A waypoint's slot: an edge crossing a layer passes through it.
  const wayH = 10
  const labelGap = 16
  // Room on the right of the last column for the loops of cycle edges.
  const loopRoom = 48

  let dialog: HTMLDialogElement | undefined = $state()
  let graph = $state.raw<Graph | null>(null)
  let loading = $state(true)
  let loadError = $state('')
  // The node under the pointer or with keyboard focus.
  let pointed = $state<string | null>(null)
  let focused = $state<string | null>(null)
  const active = $derived(pointed ?? focused)

  $effect(() => {
    if (dialog && !dialog.open) dialog.showModal()
  })

  let call: CancellablePromise<Graph> | null = null

  async function load() {
    void call?.cancel()
    loading = true
    // The services with containers this load sees; a change while it runs
    // loads again after it.
    loadedKey = untrack(() => serviceKey)
    const c = App.ProjectGraph(project)
    call = c
    try {
      const g = await c
      if (call !== c) return
      graph = g
      loadError = ''
    } catch (err) {
      if (call !== c) return
      loadError = errorText(err)
    } finally {
      if (call === c) loading = false
    }
  }

  $effect(() => {
    void load()
    return () => void call?.cancel()
  })

  const byService = $derived(containersByService(project.name, docker.containers))

  // Read from labels, the graph knows only services with containers: read
  // it again when one appears or goes away.
  const serviceKey = $derived([...byService.keys()].sort().join(','))
  let loadedKey = ''
  $effect(() => {
    const key = serviceKey
    if (loading || graph?.source !== 'labels') return
    if (key !== loadedKey) void load()
  })

  const nodes = $derived(graph?.nodes ?? [])
  const edges = $derived(graph?.edges ?? [])

  // Read from compose, the graph is read once; a container of a service it
  // does not know means the compose files changed: read them again, once
  // for each such set of services.
  const unknownKey = $derived.by(() => {
    const known = new Set(nodes.map((n) => n.service))
    return [...byService.keys()].filter((s) => !known.has(s)).sort().join(',')
  })
  let reloadedFor = ''
  $effect(() => {
    const key = unknownKey
    if (loading || graph?.source !== 'compose' || key === '' || key === reloadedFor) return
    reloadedFor = key
    void load()
  })

  const oneShot = $derived(new Set(edges.filter((e) => e.condition === conditionCompleted).map((e) => e.from)))
  const live = $derived(new Map(nodes.map((n) => [n.service, liveOf(byService.get(n.service), oneShot.has(n.service))])))
  const noLive: Live = { replicas: [], worst: null, phase: 'none', oneShot: false }
  const liveFor = (s: string) => live.get(s) ?? noLive

  // A layer is a stack of slots, nodes and the waypoints of edges that
  // cross it, in Go's row order; columns are centred on the tallest one.
  const colX = (layer: number) => pad + layer * (nodeW + colGap)

  const geometry = $derived.by(() => {
    type Slot = { row: number; h: number; key: string }
    const layers = new Map<number, Slot[]>()
    const add = (layer: number, slot: Slot) => {
      const l = layers.get(layer) ?? []
      l.push(slot)
      layers.set(layer, l)
    }
    const layerOf = new Map(nodes.map((n) => [n.service, n.layer]))
    for (const n of nodes) add(n.layer, { row: n.row, h: nodeH, key: n.service })
    edges.forEach((e, i) => {
      const from = layerOf.get(e.from) ?? 0
      ;(e.via ?? []).forEach((row, j) => add(from + 1 + j, { row, h: wayH, key: `${i}:${j}` }))
    })
    const height = new Map<number, number>()
    for (const [l, slots] of layers) {
      slots.sort((a, b) => a.row - b.row)
      height.set(l, slots.reduce((sum, sl) => sum + sl.h, 0) + rowGap * (slots.length - 1))
    }
    const tallest = Math.max(nodeH, ...height.values())
    const top = new Map<string, number>()
    for (const [l, slots] of layers) {
      let y = pad + (tallest - (height.get(l) ?? 0)) / 2
      for (const sl of slots) {
        top.set(sl.key, y)
        y += sl.h + rowGap
      }
    }
    const at = new Map<string, { x: number; y: number }>()
    for (const n of nodes) at.set(n.service, { x: colX(n.layer), y: top.get(n.service) ?? pad })
    // The centre line of each waypoint, by edge.
    const ways = edges.map((e, i) => (e.via ?? []).map((_, j) => (top.get(`${i}:${j}`) ?? pad) + wayH / 2))
    const count = Math.max(1, ...[...layers.keys()].map((l) => l + 1))
    const cycles = nodes.some((n) => n.cycle)
    return {
      at,
      ways,
      width: pad * 2 + count * nodeW + (count - 1) * colGap + (cycles ? loopRoom : 0),
      height: pad * 2 + tallest,
    }
  })

  type Drawn = { edge: GraphEdge; d: string; lx: number; ly: number; group: string; state: string; label: string }

  // A curve from (x1, y1) to (x2, y2) that leaves and arrives level.
  const curve = (x1: number, y1: number, x2: number, y2: number) => {
    const dx = Math.max(20, (x2 - x1) / 2)
    return `C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`
  }

  const drawn = $derived.by(() => {
    const out: Drawn[] = []
    edges.forEach((e, i) => {
      const a = geometry.at.get(e.from)
      const b = geometry.at.get(e.to)
      if (!a || !b) return
      let d: string
      let lx: number
      let ly: number
      if (e.from === e.to) {
        // A service that depends on itself: a loop on its right side.
        const x = a.x + nodeW
        const y = a.y + nodeH / 2
        d = `M ${x} ${y - 10} C ${x + 36} ${y - 34}, ${x + 36} ${y + 34}, ${x + 2} ${y + 10}`
        lx = x + 30
        ly = y
      } else if (a.x === b.x) {
        // Within a column, as the services of a cycle are: a bow on the
        // right that stays in the gap before the next column.
        const x = a.x + nodeW
        const y1 = a.y + nodeH / 2
        const y2 = b.y + nodeH / 2
        const bow = Math.min(colGap * 0.6, 28 + Math.abs(y2 - y1) / 6)
        d = `M ${x} ${y1} C ${x + bow} ${y1}, ${x + bow} ${y2}, ${x + 2} ${y2}`
        lx = x + bow * 0.75
        ly = (y1 + y2) / 2
      } else {
        // Through the waypoints: a curve across each gap, a straight run
        // across each layer in between.
        let x = a.x + nodeW
        let y = a.y + nodeH / 2
        d = `M ${x} ${y}`
        const ways = geometry.ways[i] ?? []
        const layer = (a.x - pad) / (nodeW + colGap)
        // The label sits in the first gap, where it belongs to its source.
        const next = ways.length > 0 ? { x: colX(layer + 1), y: ways[0] } : { x: b.x - 2, y: b.y + nodeH / 2 }
        lx = (x + next.x) / 2
        ly = (y + next.y) / 2
        ways.forEach((wy, j) => {
          const left = colX(layer + 1 + j)
          d += ` ${curve(x, y, left, wy)} H ${left + nodeW}`
          x = left + nodeW
          y = wy
        })
        d += ` ${curve(x, y, b.x - 2, b.y + nodeH / 2)}`
      }
      const state = edgeState(e, liveFor(e.from), liveFor(e.to))
      out.push({ edge: e, d, lx, ly, group: e.from, state, label: conditionLabel(e.condition) })
    })
    spreadLabels(
      out.filter((l) => l.label),
      labelGap,
    )
    return out
  })

  const chain = $derived(active ? chainOf(active, edges) : null)

  function edgeTitle(e: GraphEdge, state: string): string {
    const what =
      e.condition === 'service_healthy'
        ? `${e.to} waits until ${e.from} is healthy`
        : e.condition === conditionCompleted
          ? `${e.to} waits until ${e.from} has completed successfully`
          : `${e.to} waits until ${e.from} has started`
    const opt = e.required ? '' : ' (optional: required: false)'
    const now = state === 'waiting' ? ' · waiting' : state === 'failed' ? ' · will not be met' : ''
    return what + opt + now
  }

  function nodeTitle(n: GraphNode, l: Live): string {
    const parts = [n.service, phaseText(l)]
    if (l.replicas.length > 1) parts.push(replicasText(l))
    if (l.worst) parts.push(l.replicas.length > 1 ? `Open ${l.worst.container.name}` : 'Open the container')
    return parts.join(' · ')
  }

  // Zoom and pan: one transform on the plane. moved says the user zoomed or
  // panned, so a resize keeps their view instead of fitting again.
  let canvas: HTMLDivElement | undefined = $state()
  let viewW = $state(0)
  let viewH = $state(0)
  let view = $state<View>({ k: 1, x: 0, y: 0 })
  // Animate the change: buttons and keys, not the wheel or a drag.
  let smooth = $state(false)
  let dragging = $state(false)
  let moved = false
  const ready = $derived(nodes.length > 0 && viewW > 0 && viewH > 0)

  // Fit when the graph first shows and when the view resizes, until the
  // user moves it; after that only keep the graph in sight. Live updates
  // change no geometry, so they move nothing.
  $effect(() => {
    if (!ready) return
    const w = geometry.width
    const h = geometry.height
    const vw = viewW
    const vh = viewH
    untrack(() => {
      if (!moved) {
        show(fitView(w, h, vw, vh), false)
        return
      }
      show(keepInView(view, w, h, vw, vh), false)
    })
  })

  // Sets the view; animate only when it changes, so a transition that
  // never starts cannot leave smooth on.
  function show(v: View, animate: boolean) {
    if (v.k === view.k && v.x === view.x && v.y === view.y) return
    smooth = animate
    view = v
  }

  function setView(v: View, animate: boolean) {
    moved = true
    show(keepInView(v, geometry.width, geometry.height, viewW, viewH), animate)
  }

  const zoomBy = (f: number) => setView(zoomAround(view, view.k * f, viewW / 2, viewH / 2), true)
  const actualSize = () => setView(zoomAround(view, 1, viewW / 2, viewH / 2), true)
  const panBy = (dx: number, dy: number) => setView({ ...view, x: view.x + dx, y: view.y + dy }, true)

  // Fit hands the view back to the window: a resize fits again.
  function fit() {
    moved = false
    show(fitView(geometry.width, geometry.height, viewW, viewH), true)
  }

  // Ctrl or Cmd with the wheel zooms around the cursor; a touchpad pinch
  // arrives the same way. A plain wheel or two-finger scroll pans.
  // TODO(linux): check that a touchpad pinch on WebKitGTK reaches the page
  // as a wheel event with ctrlKey and does not zoom the whole page.
  function onWheel(e: WheelEvent) {
    if (!ready || !canvas) return
    e.preventDefault()
    const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? viewH : 1
    const dx = e.deltaX * unit
    const dy = e.deltaY * unit
    if (e.ctrlKey || e.metaKey) {
      const r = canvas.getBoundingClientRect()
      const f = Math.exp(-Math.max(-100, Math.min(100, dy)) * 0.002)
      setView(zoomAround(view, view.k * f, e.clientX - r.left - canvas.clientLeft, e.clientY - r.top - canvas.clientTop), false)
    } else if (e.shiftKey && dx === 0) {
      setView({ ...view, x: view.x - dy }, false)
    } else {
      setView({ ...view, x: view.x - dx, y: view.y - dy }, false)
    }
  }

  // Svelte adds wheel handlers as passive; this one must prevent the
  // page's own zoom and scroll.
  $effect(() => {
    const el = canvas
    if (!el) return
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  })

  // A drag pans, from the background or from a node; one that moved more
  // than a few px is not a click.
  const dragSlop = 4
  let drag: { id: number; sx: number; sy: number; x: number; y: number; on: boolean } | null = null
  let swallowClick = false

  function onPointerDown(e: PointerEvent) {
    if (e.button !== 0 || !ready) return
    swallowClick = false
    if ((e.target as Element).closest('.zoom')) return
    drag = { id: e.pointerId, sx: e.clientX, sy: e.clientY, x: view.x, y: view.y, on: false }
    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', endDrag)
    window.addEventListener('pointercancel', endDrag)
  }

  function onPointerMove(e: PointerEvent) {
    if (!drag || e.pointerId !== drag.id) return
    const dx = e.clientX - drag.sx
    const dy = e.clientY - drag.sy
    if (!drag.on && Math.hypot(dx, dy) < dragSlop) return
    drag.on = true
    dragging = true
    setView({ k: view.k, x: drag.x + dx, y: drag.y + dy }, false)
  }

  function endDrag(e: PointerEvent) {
    if (!drag || e.pointerId !== drag.id) return
    // The click that follows this pointerup, if any, comes in the same
    // task; one that never comes (the drag ended outside) must not eat the
    // next real click.
    if (drag.on) {
      swallowClick = true
      setTimeout(() => (swallowClick = false), 0)
    }
    drag = null
    dragging = false
    stopDrag()
  }

  function stopDrag() {
    window.removeEventListener('pointermove', onPointerMove)
    window.removeEventListener('pointerup', endDrag)
    window.removeEventListener('pointercancel', endDrag)
  }

  $effect(() => stopDrag)

  function onClickCapture(e: MouseEvent) {
    // detail 0: Enter or Space on a node, never part of a drag.
    if (!swallowClick || e.detail === 0) return
    swallowClick = false
    e.stopPropagation()
    e.preventDefault()
  }

  function onKey(e: KeyboardEvent) {
    if (!ready || e.ctrlKey || e.metaKey || e.altKey) return
    const step = 48
    switch (e.key) {
      case '+':
      case '=':
        zoomBy(1.25)
        break
      case '-':
      case '_':
        zoomBy(0.8)
        break
      case '0':
        actualSize()
        break
      case 'f':
      case 'F':
        fit()
        break
      case 'ArrowLeft':
        panBy(step, 0)
        break
      case 'ArrowRight':
        panBy(-step, 0)
        break
      case 'ArrowUp':
        panBy(0, step)
        break
      case 'ArrowDown':
        panBy(0, -step)
        break
      default:
        return
    }
    e.preventDefault()
  }

  // Focus moving to a node out of sight scrolls the canvas, which has no
  // scrolling of its own: undo that and pan to the node instead.
  function onScroll() {
    if (canvas && (canvas.scrollLeft !== 0 || canvas.scrollTop !== 0)) {
      canvas.scrollLeft = 0
      canvas.scrollTop = 0
    }
  }

  function reveal(service: string) {
    const p = geometry.at.get(service)
    if (!p) return
    const m = 12
    const left = p.x * view.k + view.x
    const top = p.y * view.k + view.y
    const right = left + nodeW * view.k
    const bottom = top + nodeH * view.k
    let dx = 0
    let dy = 0
    if (left < m) dx = m - left
    else if (right > viewW - m) dx = viewW - m - right
    if (top < m) dy = m - top
    else if (bottom > viewH - m) dy = viewH - m - bottom
    if (dx !== 0 || dy !== 0) panBy(dx, dy)
  }

  // Keyboard focus follows the chain and brings the node into view; focus
  // from a click would pan under a starting drag.
  function keyboardFocus(el: HTMLElement): boolean {
    try {
      return el.matches(':focus-visible')
    } catch {
      return true
    }
  }

  function openNode(l: Live) {
    if (!l.worst) return
    const id = l.worst.container.id
    close()
    router.go(href.container(id))
  }

  function close() {
    void call?.cancel()
    if (dialog?.open) dialog.close()
    onclose()
  }

  const counts = $derived.by(() => {
    let up = 0
    for (const n of nodes) {
      const p = liveFor(n.service).phase
      if (p === 'running' || p === 'healthy' || p === 'completed') up++
    }
    return { up, all: nodes.filter((n) => !n.undefined).length }
  })
</script>

<dialog class="confirm graph" bind:this={dialog} oncancel={close} aria-labelledby="graph-title">
  <div class="head">
    <div class="titles">
      <h2 id="graph-title">Dependencies · {project.name}</h2>
      <p class="sub">
        Start order, left to right: each arrow leads to the services that wait for it.
        {#if graph && nodes.length > 0}<span class="count">{counts.up} of {counts.all} up</span>{/if}
      </p>
    </div>
    <button
      class="ib"
      aria-label="Reload"
      title="Read the compose files again"
      disabled={loading}
      onclick={() => void load()}
    >
      {#if loading && graph}<Spinner />{:else}<Icon name="restart" size={15} />{/if}
    </button>
    <button class="ib" aria-label="Close" title="Close" onclick={close}><Icon name="close" /></button>
  </div>

  {#if loadError}
    <div class="banner failed" role="alert">
      <span class="grow">{graph ? `Could not read the graph again: ${loadError}` : loadError}</span>
      <button class="btn small" disabled={loading} onclick={() => void load()}>Retry</button>
    </div>
  {/if}

  {#if graph?.warning}
    <p class="banner warn" role="alert">{graph.warning}</p>
  {/if}
  {#if graph?.source === 'labels'}
    <p class="banner" title={graph.reason}>
      docker compose config failed, so this comes from the labels of the containers: only services with a
      container are shown, with the ones they depend on. Profiles and <span class="mono">required: false</span> are
      not known.
      <span class="reason mono">{graph.reason}</span>
    </p>
  {/if}

  <!-- The graph takes keys for zoom and pan while it has focus. -->
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex -->
  <div
    class="canvas"
    class:dragging
    class:pannable={ready}
    role="application"
    aria-label="Dependency graph. Plus and minus zoom, 0 shows actual size, F fits, arrow keys move."
    tabindex="0"
    bind:this={canvas}
    bind:clientWidth={viewW}
    bind:clientHeight={viewH}
    onpointerdown={onPointerDown}
    onclickcapture={onClickCapture}
    onkeydown={onKey}
    onscroll={onScroll}
  >
    {#if loading && !graph}
      <div class="empty"><Spinner /> Reading the compose project…</div>
    {:else if !graph}
      <div class="empty">No graph to show.</div>
    {:else if nodes.length === 0}
      <div class="empty">This project defines no services.</div>
    {:else}
      <div
        class="plane"
        class:smooth
        style:width="{geometry.width}px"
        style:height="{geometry.height}px"
        style:transform="translate({view.x}px, {view.y}px) scale({view.k})"
        ontransitionend={(e) => {
          if (e.target === e.currentTarget && e.propertyName === 'transform') smooth = false
        }}
      >
        <svg width={geometry.width} height={geometry.height} aria-hidden="true">
          <defs>
            {#each ['idle', 'met', 'waiting', 'failed', 'hi'] as kind (kind)}
              <marker
                id="arrow-{kind}"
                class="arrow {kind}"
                viewBox="0 0 10 10"
                refX="9"
                refY="5"
                markerWidth="8"
                markerHeight="8"
                markerUnits="userSpaceOnUse"
                orient="auto"
              >
                <path d="M 0 0 L 10 5 L 0 10 z" />
              </marker>
            {/each}
          </defs>
          {#each drawn as l (l.edge.from + '>' + l.edge.to)}
            {@const hi = chain?.edges.has(l.edge) ?? false}
            {@const dim = chain !== null && !hi}
            <path
              class="edge {l.state}"
              class:optional={!l.edge.required}
              class:hi
              class:dim
              d={l.d}
              marker-end="url(#arrow-{hi ? 'hi' : l.state})"
            >
              <title>{edgeTitle(l.edge, l.state)}</title>
            </path>
          {/each}
        </svg>

        {#each drawn as l (l.edge.from + '>' + l.edge.to)}
          {#if l.label}
            {@const dim = chain !== null && !chain.edges.has(l.edge)}
            <span
              class="elabel {l.state}"
              class:dim
              style:left="{l.lx}px"
              style:top="{l.ly}px"
              title={edgeTitle(l.edge, l.state)}
            >
              {l.label}
            </span>
          {/if}
        {/each}

        {#each nodes as n (n.service)}
          {@const p = geometry.at.get(n.service)!}
          {@const l = liveFor(n.service)}
          {@const dim = chain !== null && !chain.nodes.has(n.service)}
          <button
            class="node {l.phase}"
            class:dim
            class:active={active === n.service}
            class:openable={l.worst !== null}
            class:cycle={n.cycle}
            style:left="{p.x}px"
            style:top="{p.y}px"
            style:width="{nodeW}px"
            style:height="{nodeH}px"
            title={nodeTitle(n, l)}
            aria-label={nodeTitle(n, l)}
            aria-disabled={l.worst === null}
            onmouseenter={() => (pointed = n.service)}
            onmouseleave={() => (pointed = null)}
            onfocus={(e) => {
              if (!keyboardFocus(e.currentTarget)) return
              focused = n.service
              reveal(n.service)
            }}
            onblur={() => (focused = null)}
            onclick={() => openNode(l)}
          >
            <span class="line">
              {#if l.worst}
                <StatusDot tone={stateTone(l.worst.container.state, l.phase === 'failed' || l.phase === 'unhealthy' ? l.phase : null)} />
              {:else}
                <span class="nodot"></span>
              {/if}
              <span class="name mono">{n.service}</span>
              {#if l.replicas.length > 1}<span class="replicas">×{l.replicas.length}</span>{/if}
            </span>
            <span class="line second">
              <span class="phase">{phaseText(l)}</span>
              {#if n.undefined && graph?.source === 'compose'}
                <span class="badge amber tag">not defined</span>
              {:else if (n.profiles ?? []).length > 0}
                <span class="badge purple tag" title="Behind profiles: {(n.profiles ?? []).join(', ')}">
                  profile: {(n.profiles ?? []).join(', ')}
                </span>
              {/if}
            </span>
          </button>
        {/each}
      </div>
    {/if}
    {#if ready}
      <div class="zoom" role="toolbar" aria-label="Zoom">
        <button class="zb" aria-label="Zoom out" title="Zoom out (−)" disabled={view.k <= minZoom + 1e-6} onclick={() => zoomBy(0.8)}>−</button>
        <span class="pct" aria-live="polite">{Math.round(view.k * 100)}%</span>
        <button class="zb" aria-label="Zoom in" title="Zoom in (+)" disabled={view.k >= maxZoom} onclick={() => zoomBy(1.25)}>+</button>
        <span class="zsep"></span>
        <button class="zb text" title="Fit the whole graph (F)" onclick={fit}>Fit</button>
        <button class="zb text" title="Actual size (0)" onclick={actualSize}>100%</button>
      </div>
    {/if}
  </div>

  <div class="legend">
    <span><svg width="26" height="8" aria-hidden="true"><path class="edge met" d="M0 4H26" /></svg>condition met</span>
    <span><svg width="26" height="8" aria-hidden="true"><path class="edge waiting still" d="M0 4H26" /></svg>waiting</span>
    <span><svg width="26" height="8" aria-hidden="true"><path class="edge idle optional" d="M0 4H26" /></svg>optional</span>
    <span>Labels name the condition when it is not “started”. Hover or focus a service to follow its chain; click to open it.</span>
  </div>
</dialog>

<style>
  dialog.graph {
    box-sizing: border-box;
    width: min(1240px, calc(100vw - 48px));
    height: calc(100vh - 48px);
    max-height: none;
    margin: 24px auto;
    padding: 16px 20px 12px;
    display: flex;
    flex-direction: column;
    gap: 10px;
    overflow: hidden;
  }

  dialog.graph:not([open]) {
    display: none;
  }

  .head {
    display: flex;
    align-items: flex-start;
    gap: 12px;
  }

  .titles {
    flex: 1;
    min-width: 0;
  }

  .titles h2 {
    margin-bottom: 4px;
  }

  .sub {
    margin: 0;
    font-size: 12px;
  }

  .count {
    margin-left: 8px;
    color: var(--text-muted);
  }

  .banner {
    margin: 0;
    padding: 8px 12px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-input);
    font-size: 12px;
  }

  .banner.failed {
    display: flex;
    align-items: center;
    gap: 12px;
    border-color: var(--border-danger);
    background: var(--bg-danger);
    color: var(--error-text);
  }

  .banner .grow {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .banner.warn {
    border-color: var(--badge-amber-bg);
    background: var(--badge-amber-bg);
    color: var(--warn-text);
  }

  .reason {
    display: block;
    margin-top: 4px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .canvas {
    position: relative;
    flex: 1;
    min-height: 0;
    overflow: hidden;
    user-select: none;
    touch-action: none;
    border: 1px solid var(--border);
    border-radius: var(--radius-control);
    background: var(--bg-code);
  }

  .canvas:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }

  .canvas.pannable {
    cursor: grab;
  }

  .canvas.dragging,
  .canvas.dragging .node {
    cursor: grabbing;
  }

  .canvas > .empty {
    margin: 16px;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
  }

  .plane {
    position: absolute;
    left: 0;
    top: 0;
    transform-origin: 0 0;
  }

  .plane.smooth {
    transition: transform 0.15s ease-out;
  }

  .zoom {
    position: absolute;
    right: 10px;
    bottom: 10px;
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 3px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-bar);
    cursor: default;
  }

  .zb {
    min-width: 26px;
    height: 24px;
    padding: 0 6px;
    border: none;
    border-radius: var(--radius-small);
    background: transparent;
    color: var(--text-button);
    font: 500 13px var(--font-sans);
    cursor: pointer;
  }

  .zb.text {
    font-size: 12px;
  }

  .zb:hover:not(:disabled) {
    background: var(--bg-button-hover);
    color: var(--text-strong);
  }

  .zb:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .zsep {
    width: 1px;
    height: 16px;
    margin: 0 3px;
    background: var(--border-control);
  }

  .pct {
    min-width: 40px;
    text-align: center;
    font-size: 12px;
    color: var(--text-muted);
    font-variant-numeric: tabular-nums;
  }

  svg {
    position: absolute;
    inset: 0;
    overflow: visible;
  }

  .edge {
    fill: none;
    stroke: var(--hollow);
    stroke-width: 1.5;
    transition:
      opacity 0.12s,
      stroke 0.12s;
  }

  .edge.met {
    stroke: #6b7480;
  }

  .edge.idle {
    stroke: #4a515b;
  }

  .edge.waiting {
    stroke: var(--amber);
    stroke-dasharray: 6 4;
    animation: march 0.6s linear infinite;
  }

  .edge.failed {
    stroke: var(--error-text);
  }

  .edge.optional {
    stroke-dasharray: 2 4;
  }

  .edge.waiting.optional {
    stroke-dasharray: 6 4;
  }

  .edge.hi {
    stroke: var(--accent);
    stroke-width: 2;
  }

  .edge.dim {
    opacity: 0.18;
  }

  .arrow path {
    fill: var(--hollow);
  }

  .arrow.met path {
    fill: #6b7480;
  }

  .arrow.idle path {
    fill: #4a515b;
  }

  .arrow.waiting path {
    fill: var(--amber);
  }

  .arrow.failed path {
    fill: var(--error-text);
  }

  .arrow.hi path {
    fill: var(--accent);
  }

  @keyframes march {
    to {
      stroke-dashoffset: -10;
    }
  }

  .elabel {
    position: absolute;
    transform: translate(-50%, -50%);
    padding: 0 5px;
    border-radius: var(--radius-badge);
    background: var(--bg-code);
    font-size: 11px;
    line-height: 16px;
    color: var(--text-muted);
    white-space: nowrap;
    pointer-events: auto;
    transition: opacity 0.12s;
  }

  .elabel.waiting {
    color: var(--warn-text);
  }

  .elabel.failed {
    color: var(--error-text);
  }

  .elabel.dim {
    opacity: 0.25;
  }

  .node {
    position: absolute;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 4px;
    padding: 0 10px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-button);
    color: var(--text);
    font: 12px var(--font-sans);
    text-align: left;
    cursor: default;
    transition:
      opacity 0.12s,
      border-color 0.12s,
      background 0.12s;
  }

  .node.openable {
    cursor: pointer;
  }

  .node:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .node.active {
    border-color: var(--accent);
  }

  .node.dim {
    opacity: 0.3;
  }

  /* Phases: no container is dim, created is outlined, waiting for health
     pulses, running is solid, failures are red. */
  .node.none {
    border-style: dashed;
    background: transparent;
    color: var(--text-muted);
  }

  .node.created,
  .node.restarting {
    background: transparent;
    border-color: var(--hollow);
  }

  .node.health {
    background: var(--badge-amber-bg);
    border-color: var(--amber);
    animation: pulse 1.4s ease-in-out infinite;
  }

  .node.running,
  .node.healthy {
    background: var(--badge-running-bg);
    border-color: #2f6b3a;
  }

  .node.completed {
    background: var(--bg-button);
    border-color: #2f6b3a;
  }

  .node.unhealthy,
  .node.failed {
    background: var(--bg-danger);
    border-color: var(--border-danger);
  }

  .node.cycle {
    box-shadow: inset 3px 0 0 var(--amber);
  }

  .node.active,
  .node:hover {
    border-color: var(--accent);
  }

  @keyframes pulse {
    50% {
      background: transparent;
      border-color: var(--badge-amber-bg);
    }
  }

  .line {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }

  .nodot {
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    border: 1.5px dashed var(--hollow);
    box-sizing: border-box;
  }

  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-strong);
  }

  .node.none .name {
    color: var(--text-muted);
  }

  .replicas {
    flex: none;
    color: var(--text-muted);
  }

  .second {
    padding-left: 15px;
    font-size: 11px;
  }

  .phase {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-muted);
  }

  .health .phase,
  .restarting .phase {
    color: var(--warn-text);
  }

  .running .phase,
  .healthy .phase,
  .completed .phase {
    color: var(--badge-running);
  }

  .unhealthy .phase,
  .failed .phase {
    color: var(--error-text);
  }

  .tag {
    flex: none;
    max-width: 96px;
    overflow: hidden;
    text-overflow: ellipsis;
    padding: 0 5px;
    font-size: 10px;
    line-height: 15px;
  }

  .legend {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 16px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .legend span {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .legend svg {
    position: static;
  }

  .edge.still {
    animation: none;
  }

  @media (prefers-reduced-motion: reduce) {
    .edge.waiting,
    .node.health {
      animation: none;
    }

    .plane.smooth {
      transition: none;
    }

    .edge,
    .elabel,
    .node {
      transition: none;
    }
  }
</style>
