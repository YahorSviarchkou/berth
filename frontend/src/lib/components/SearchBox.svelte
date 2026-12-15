<script lang="ts">
  import Icon from './Icon.svelte'

  let {
    value = $bindable(''),
    placeholder,
    label,
    compact = false,
  }: { value?: string; placeholder: string; label: string; compact?: boolean } = $props()
</script>

<label class="search" class:compact>
  <span class="icon"><Icon name="search" size={14} /></span>
  <input type="search" bind:value {placeholder} aria-label={label} />
</label>

<style>
  .search {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 34px;
    box-sizing: border-box;
    padding: 0 12px;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-input);
    flex: 1 1 260px;
    max-width: 360px;
  }

  .search.compact {
    height: 32px;
    flex: 0 1 280px;
  }

  .icon {
    display: inline-flex;
    color: var(--text-muted);
  }

  input {
    flex: 1;
    min-width: 0;
    background: transparent;
    border: 0;
    outline: none;
    color: var(--text);
    font: 13px var(--font-sans);
  }
</style>
