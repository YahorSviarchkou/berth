<script lang="ts" generics="K extends string">
  let {
    options,
    value = $bindable(),
    label,
  }: { options: { key: K; label: string; count: number }[]; value: K; label: string } = $props()
</script>

<div class="chips" role="group" aria-label={label}>
  {#each options as o (o.key)}
    <button class:active={value === o.key} aria-pressed={value === o.key} onclick={() => (value = o.key)}>
      {o.label} · {o.count}
    </button>
  {/each}
</div>

<style>
  .chips {
    display: flex;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    overflow: hidden;
  }

  button {
    height: 34px;
    padding: 0 12px;
    border: 0;
    border-left: 1px solid var(--border-control);
    background: transparent;
    color: var(--text-secondary);
    font: 500 12px var(--font-sans);
    cursor: pointer;
  }

  button:first-child {
    border-left: 0;
  }

  button:hover:not(.active) {
    background: var(--bg-row-hover);
  }

  button.active {
    background: var(--bg-hover);
    color: var(--text-strong);
  }
</style>
