<!--
  Rows of a table body. Past `threshold` rows only the rows in view of the
  nearest [data-scroller] ancestor are rendered, between two spacer rows.
  Rows must keep the fixed `rowHeight` for the spacers to line up.
-->
<script lang="ts" generics="T">
  import type { Snippet } from 'svelte'

  let {
    items,
    key,
    row,
    rowHeight,
    colspan,
    threshold = 200,
    overscan = 10,
  }: {
    items: T[]
    key: (item: T) => string
    row: Snippet<[T]>
    rowHeight: number
    colspan: number
    threshold?: number
    overscan?: number
  } = $props()

  let anchor: HTMLTableRowElement | undefined = $state()
  let top = $state(0)
  let viewport = $state(0)

  const virtual = $derived(items.length > threshold)

  $effect(() => {
    if (!virtual || !anchor) return
    const scroller = anchor.closest<HTMLElement>('[data-scroller]')
    if (!scroller) return
    const el = anchor
    const update = () => {
      top = scroller.getBoundingClientRect().top - el.getBoundingClientRect().top
      viewport = scroller.clientHeight
    }
    update()
    scroller.addEventListener('scroll', update, { passive: true })
    const ro = new ResizeObserver(update)
    ro.observe(scroller)
    // Content above the rows can change height without a scroll event, as
    // when a group higher up collapses; the screen's own blocks resize then.
    for (const child of scroller.children) ro.observe(child)
    return () => {
      scroller.removeEventListener('scroll', update)
      ro.disconnect()
    }
  })

  // Content above the table can change height (filters, notes) without a
  // scroll event, so measure again whenever the rows change.
  $effect(() => {
    void items
    if (!virtual || !anchor) return
    const scroller = anchor.closest<HTMLElement>('[data-scroller]')
    if (scroller) top = scroller.getBoundingClientRect().top - anchor.getBoundingClientRect().top
  })

  const range = $derived.by(() => {
    if (!virtual) return { start: 0, end: items.length }
    const start = Math.max(0, Math.floor(top / rowHeight) - overscan)
    const end = Math.min(items.length, Math.ceil((top + viewport) / rowHeight) + overscan)
    return { start, end: Math.max(start, end) }
  })

  const shown = $derived(virtual ? items.slice(range.start, range.end) : items)
</script>

{#if virtual}
  <tr class="spacer" bind:this={anchor} style:height="{range.start * rowHeight}px" aria-hidden="true">
    <td {colspan}></td>
  </tr>
{/if}
{#each shown as item (key(item))}
  {@render row(item)}
{/each}
{#if virtual}
  <tr class="spacer" style:height="{(items.length - range.end) * rowHeight}px" aria-hidden="true">
    <td {colspan}></td>
  </tr>
{/if}
