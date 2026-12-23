<script lang="ts">
  import type { Tone } from '../containers'

  let { tone, size = 8 }: { tone: Tone; size?: number } = $props()
</script>

<span class="dot {tone}" style:width="{size}px" style:height="{size}px"></span>

<style>
  .dot {
    display: inline-block;
    flex: none;
    border-radius: 50%;
    box-sizing: border-box;
  }

  .running {
    background: var(--green);
  }

  .busy {
    background: var(--amber);
  }

  .stopped {
    border: 1.5px solid var(--hollow);
  }

  /* Hollow like every stopped container, so red never reads as running. */
  .failed {
    border: 1.5px solid var(--error-text);
  }
</style>
