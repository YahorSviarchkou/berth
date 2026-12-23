<script lang="ts" module>
  export type IconName =
    | 'stop'
    | 'play'
    | 'restart'
    | 'trash'
    | 'copy'
    | 'folder'
    | 'term'
    | 'search'
    | 'file'
    | 'back'
    | 'download'
    | 'eye'
    | 'eye-off'
    | 'close'
    | 'expand'
    | 'collapse'
    | 'chevron'
    | 'edit'
    | 'plus'
    | 'caret'
    | 'more'
    | 'graph'
    | 'list'
    | 'build'
    | 'bell'
</script>

<script lang="ts">
  let { name, size = 16 }: { name: IconName; size?: number } = $props()
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 24 24"
  aria-hidden="true"
  fill="none"
  stroke="currentColor"
  stroke-width="2"
  stroke-linecap="round"
  stroke-linejoin="round"
>
  {#if name === 'stop'}
    <rect x="6" y="6" width="12" height="12" rx="1.5" />
  {:else if name === 'play'}
    <path d="M7 5l12 7-12 7z" />
  {:else if name === 'restart'}
    <path d="M20 12a8 8 0 1 1-2.3-5.7M20 4v5h-5" />
  {:else if name === 'trash'}
    <path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13" />
  {:else if name === 'copy'}
    <rect x="8" y="8" width="12" height="12" rx="2" />
    <path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3" />
  {:else if name === 'folder'}
    <path d="M3 7h7l2 2h9v10H3z" />
  {:else if name === 'term'}
    <rect x="3" y="4" width="18" height="16" rx="2" />
    <path d="M7 9l3 3-3 3M12 15h5" />
  {:else if name === 'search'}
    <circle cx="11" cy="11" r="7" />
    <path d="M20 20l-4-4" />
  {:else if name === 'file'}
    <path d="M6 3h8l4 4v14H6z" stroke-width="1.8" />
  {:else if name === 'back'}
    <path d="M15 6l-6 6 6 6" />
  {:else if name === 'download'}
    <path d="M12 4v11M7 10l5 5 5-5M5 20h14" />
  {:else if name === 'eye'}
    <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z" />
    <circle cx="12" cy="12" r="3" />
  {:else if name === 'close'}
    <path d="M6 6l12 12M18 6L6 18" />
  {:else if name === 'expand'}
    <path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" />
  {:else if name === 'collapse'}
    <path d="M9 4v5H4M15 4v5h5M9 20v-5H4M15 20v-5h5" />
  {:else if name === 'chevron'}
    <path d="M9 6l6 6-6 6" />
  {:else if name === 'edit'}
    <path d="M4 20h4L19 9l-4-4L4 16z" />
  {:else if name === 'plus'}
    <path d="M12 5v14M5 12h14" />
  {:else if name === 'more'}
    <circle cx="5" cy="12" r="1.3" fill="currentColor" />
    <circle cx="12" cy="12" r="1.3" fill="currentColor" />
    <circle cx="19" cy="12" r="1.3" fill="currentColor" />
  {:else if name === 'caret'}
    <path d="M7 10l5 5 5-5" />
  {:else if name === 'build'}
    <path d="M13 4l7 7-2.5 2.5-7-7zM11.5 8.5L4 16l4 4 7.5-7.5" />
  {:else if name === 'bell'}
    <path d="M6 10a6 6 0 0 1 12 0c0 5 2 6 2 6H4s2-1 2-6M10 20a2 2 0 0 0 4 0" />
  {:else if name === 'eye-off'}
    <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z" />
    <circle cx="12" cy="12" r="3" />
    <path d="M4 4l16 16" />
  {:else if name === 'list'}
    <path d="M9 6h11M9 12h11M9 18h11" />
    <circle cx="4.5" cy="6" r="1.3" fill="currentColor" stroke="none" />
    <circle cx="4.5" cy="12" r="1.3" fill="currentColor" stroke="none" />
    <circle cx="4.5" cy="18" r="1.3" fill="currentColor" stroke="none" />
  {:else if name === 'graph'}
    <rect x="3" y="4" width="6" height="5" rx="1" />
    <rect x="3" y="15" width="6" height="5" rx="1" />
    <rect x="15" y="9.5" width="6" height="5" rx="1" />
    <path d="M9 6.5h2.5a1.5 1.5 0 0 1 1.5 1.5v6.5a1.5 1.5 0 0 0 1.5 1.5H9M13 12h2" />
  {/if}
</svg>
