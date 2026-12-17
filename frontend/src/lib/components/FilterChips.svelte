<script lang="ts" generics="K extends string">
  let {
    options,
    value = $bindable(),
    label,
  }: { options: { key: K; label: string; count: number }[]; value: K; label: string } = $props()
</script>

<!-- Next to the search box, so as tall as it is. -->
<div class="segmented large" role="group" aria-label={label}>
  {#each options as o (o.key)}
    <button class:on={value === o.key} aria-pressed={value === o.key} onclick={() => (value = o.key)}>
      {o.label} · {o.count}
    </button>
  {/each}
</div>
