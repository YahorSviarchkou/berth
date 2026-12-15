<script lang="ts">
  let { size = 12, label = 'Loading' }: { size?: number; label?: string } = $props()
</script>

<span class="spinner" role="status" aria-label={label} style:width="{size}px" style:height="{size}px"></span>

<style>
  .spinner {
    display: inline-block;
    box-sizing: border-box;
    border: 2px solid var(--border-control);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
    vertical-align: middle;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
