<script lang="ts">
  import { copyText } from '../ui.svelte'
  import Icon from './Icon.svelte'

  let {
    text,
    copyLabel = 'Copy',
    size = 12,
    display,
  }: { text: string; copyLabel?: string; size?: number; display?: string } = $props()
</script>

<!-- display is a shortened form to show; Copy and the tooltip keep the full text. -->
<div class="cmd">
  <code style:font-size="{size}px" title={display && display !== text ? text : undefined}>{display ?? text}</code>
  <button class="btn small" onclick={() => copyText(text)}><Icon name="copy" size={14} />{copyLabel}</button>
</div>
