<!--
  An overflow menu: a trigger button that discloses a list of actions. The
  list is fixed to the viewport, so no scroller or panel clips it; it opens
  below the trigger, or above when there is no room, and stays on screen.
  Only one menu is open at a time. Items are buttons with the class
  "menu-item"; a disabled item keeps aria-disabled, so it stays focusable
  and its tooltip says why.
-->
<script lang="ts" module>
  let openMenu = $state(0)
  let nextId = 1
</script>

<script lang="ts">
  import { tick, type Snippet } from 'svelte'
  import Icon from './Icon.svelte'
  import Spinner from './Spinner.svelte'

  let {
    label,
    busy = false,
    busyTitle = '',
    disabled = '',
    onopen,
    children,
  }: {
    label: string
    busy?: boolean
    busyTitle?: string
    // Why the menu cannot open now; empty while it can.
    disabled?: string
    onopen?: () => void
    children: Snippet<[() => void]>
  } = $props()

  const id = nextId++
  const popId = `menu-${id}`
  const open = $derived(openMenu === id)

  let root: HTMLDivElement | undefined = $state()
  let trigger: HTMLButtonElement | undefined = $state()
  let pop: HTMLDivElement | undefined = $state()
  let pos = $state({ left: 0, top: 0, maxHeight: 0 })

  const margin = 8

  function items(): HTMLElement[] {
    return pop ? [...pop.querySelectorAll<HTMLElement>('.menu-item')] : []
  }

  async function toggle(e: MouseEvent) {
    if (open) {
      close(false)
      return
    }
    openMenu = id
    onopen?.()
    await tick()
    place()
    // Opened from the keyboard: start on the first item.
    if (e.detail === 0) items()[0]?.focus()
  }

  function close(refocus: boolean) {
    if (openMenu === id) openMenu = 0
    if (refocus) trigger?.focus()
  }

  function place() {
    if (!trigger || !pop) return
    const r = trigger.getBoundingClientRect()
    const w = pop.offsetWidth
    const vw = window.innerWidth
    const vh = window.innerHeight
    const maxHeight = vh - 2 * margin
    const h = Math.min(pop.scrollHeight, maxHeight)
    const left = Math.max(margin, Math.min(r.right - w, vw - w - margin))
    let top = r.bottom + 4
    if (top + h > vh - margin) top = r.top - h - 4
    top = Math.max(margin, Math.min(top, vh - h - margin))
    pos = { left, top, maxHeight }
  }

  $effect(() => {
    if (!open || !pop) return
    // Items that change while it is open (a run starts, scenarios load)
    // change its size.
    const sized = new ResizeObserver(() => place())
    sized.observe(pop)
    const away = (e: PointerEvent) => {
      if (root && !root.contains(e.target as Node)) close(false)
    }
    const reflow = () => place()
    document.addEventListener('pointerdown', away)
    window.addEventListener('resize', reflow)
    window.addEventListener('scroll', reflow, true)
    return () => {
      sized.disconnect()
      document.removeEventListener('pointerdown', away)
      window.removeEventListener('resize', reflow)
      window.removeEventListener('scroll', reflow, true)
    }
  })

  function onfocusout(e: FocusEvent) {
    const next = e.relatedTarget as Node | null
    if (open && next && root && !root.contains(next)) close(false)
  }

  function onkeydown(e: KeyboardEvent) {
    if (!open) return
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      close(true)
      return
    }
    const list = items()
    if (list.length === 0) return
    const at = list.indexOf(document.activeElement as HTMLElement)
    let next = -1
    if (e.key === 'ArrowDown') next = at < 0 ? 0 : (at + 1) % list.length
    else if (e.key === 'ArrowUp') next = at < 0 ? list.length - 1 : (at - 1 + list.length) % list.length
    else if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = list.length - 1
    if (next >= 0) {
      e.preventDefault()
      list[next].focus()
    }
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="menu" bind:this={root} {onfocusout} {onkeydown}>
  <button
    bind:this={trigger}
    class="ib trigger"
    class:open
    aria-label={label}
    aria-expanded={open}
    aria-controls={popId}
    title={disabled || (busy && busyTitle ? busyTitle : label)}
    disabled={!!disabled}
    onclick={toggle}
  >
    {#if busy}<Spinner size={14} label={busyTitle || 'Running'} />{:else}<Icon name="more" />{/if}
  </button>
  {#if open}
    <div
      id={popId}
      class="pop"
      bind:this={pop}
      style:left="{pos.left}px"
      style:top="{pos.top}px"
      style:max-height={pos.maxHeight ? `${pos.maxHeight}px` : undefined}
    >
      <!-- An item closes the menu and hands focus back to the trigger, so a dialog it opens returns there. -->
      {@render children(() => close(true))}
    </div>
  {/if}
</div>

<style>
  .menu {
    display: inline-flex;
  }

  .trigger {
    border-color: var(--border-control);
    background: var(--bg-button);
  }

  .trigger.open {
    background: var(--bg-hover);
    color: var(--text-strong);
  }

  .pop {
    position: fixed;
    z-index: 30;
    min-width: 220px;
    max-width: min(340px, calc(100vw - 16px));
    overflow: auto;
    padding: 4px;
    box-sizing: border-box;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-button);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
  }

  .pop :global(.menu-item) {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-height: 30px;
    padding: 5px 8px;
    border: 0;
    border-radius: var(--radius-small);
    background: transparent;
    color: var(--text-button);
    font: 12px var(--font-sans);
    text-align: left;
    cursor: pointer;
    box-sizing: border-box;
    text-decoration: none;
  }

  .pop :global(.menu-item:hover:not([aria-disabled='true'])),
  .pop :global(.menu-item:focus-visible) {
    background: var(--bg-hover);
    color: var(--text-strong);
    text-decoration: none;
    outline: none;
  }

  .pop :global(.menu-item[aria-disabled='true']) {
    opacity: 0.45;
    cursor: default;
  }

  .pop :global(.menu-item.danger:hover:not([aria-disabled='true'])),
  .pop :global(.menu-item.danger:focus-visible:not([aria-disabled='true'])) {
    background: var(--bg-danger);
    color: var(--action-remove);
  }

  .pop :global(.menu-item:not([aria-disabled='true']) .lead.start) {
    color: var(--action-start);
  }

  .pop :global(.menu-sep) {
    height: 1px;
    margin: 4px 0;
    background: var(--border-control);
  }

  .pop :global(.menu-head) {
    padding: 6px 8px 2px;
    font-size: 11px;
    color: var(--text-muted);
  }
</style>
