<script lang="ts">
  let { values }: { values: number[] } = $props()

  const points = $derived.by(() => {
    if (values.length < 2) return ''
    const max = Math.max(1, ...values)
    const step = 200 / (values.length - 1)
    return values.map((v, i) => `${(i * step).toFixed(1)},${(34 - (v / max) * 32).toFixed(1)}`).join(' ')
  })
</script>

<svg viewBox="0 0 200 36" preserveAspectRatio="none" aria-hidden="true">
  {#if points}
    <polyline {points} fill="none" stroke="var(--accent)" stroke-width="1.5" vector-effect="non-scaling-stroke" />
  {/if}
</svg>

<style>
  svg {
    width: 100%;
    height: 36px;
  }
</style>
