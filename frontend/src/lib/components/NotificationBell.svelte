<!--
  The bell at the end of the header and its panel: what ended, broke or was
  done outside Berth, and the logs exported, newest first, each entry leading
  to its container, project, run or file, and the switch for desktop
  notifications.
-->
<script lang="ts">
  import { tick } from 'svelte'
  import { Kind, type Notice } from '../../../bindings/github.com/YahorSviarchkou/berth/internal/notices'
  import { abbreviateHome, compactAgo, plural } from '../format'
  import { notices, noticeTone } from '../notices.svelte'
  import Icon from './Icon.svelte'
  import StatusDot from './StatusDot.svelte'

  let root: HTMLDivElement | undefined = $state()
  let trigger: HTMLButtonElement | undefined = $state()
  let pop: HTMLDivElement | undefined = $state()

  const label = $derived(
    notices.unread > 0
      ? `Notifications, ${plural(notices.unread, 'new problem')}`
      : notices.news
        ? 'Notifications, new activity'
        : 'Notifications',
  )

  function close(refocus: boolean) {
    notices.panel = false
    if (refocus) trigger?.focus()
  }

  function toggle() {
    if (notices.panel) close(false)
    else notices.openPanel()
  }

  function open(n: Notice) {
    // The entry goes away with the panel, so the focus returns to the bell.
    if (notices.open(n)) trigger?.focus()
  }

  async function clear() {
    // The button is disabled with the list empty.
    pop?.focus()
    await notices.clear()
  }

  $effect(() => {
    if (!notices.panel) return
    void tick().then(() => pop?.focus())
    const away = (e: PointerEvent) => {
      if (root && !root.contains(e.target as Node)) close(false)
    }
    document.addEventListener('pointerdown', away)
    return () => document.removeEventListener('pointerdown', away)
  })

  // Full-screen logs take the header away, and the panel with it.
  $effect(() => () => {
    notices.panel = false
  })

  function onfocusout(e: FocusEvent) {
    const next = e.relatedTarget as Node | null
    if (notices.panel && next && root && !root.contains(next)) close(false)
  }

  function onkeydown(e: KeyboardEvent) {
    if (!notices.panel) return
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      close(true)
      return
    }
    const list = pop ? [...pop.querySelectorAll<HTMLElement>('.entry')] : []
    if (list.length === 0) return
    const at = list.indexOf(document.activeElement as HTMLElement)
    let next = -1
    if (e.key === 'ArrowDown') next = Math.min(at + 1, list.length - 1)
    else if (e.key === 'ArrowUp') next = at < 0 ? list.length - 1 : Math.max(at - 1, 0)
    else if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = list.length - 1
    if (next >= 0) {
      e.preventDefault()
      list[next].focus()
    }
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="bell" bind:this={root} {onfocusout} {onkeydown}>
  <button
    bind:this={trigger}
    type="button"
    class="ib"
    class:open={notices.panel}
    aria-label={label}
    aria-expanded={notices.panel}
    aria-controls="notifications"
    title={label}
    onclick={toggle}
  >
    <Icon name="bell" size={18} />
    {#if notices.unread > 0}
      <span class="count" aria-hidden="true">{notices.unread > 9 ? '9+' : notices.unread}</span>
    {:else if notices.news}
      <span class="news" aria-hidden="true"></span>
    {/if}
  </button>
  {#if notices.panel}
    <div id="notifications" class="pop" role="dialog" aria-label="Notifications" tabindex="-1" bind:this={pop}>
      <div class="head">
        <h2>Notifications</h2>
        <button class="btn small" disabled={notices.items.length === 0} onclick={() => void clear()}>Clear all</button>
      </div>
      {#if notices.items.length === 0}
        <p class="none">Nothing yet.</p>
      {:else}
        <ul>
          {#each notices.items as n (n.id)}
            {@const tone = noticeTone(n)}
            {@const gone = notices.gone(n)}
            <li>
              <button
                type="button"
                class="entry"
                aria-disabled={gone}
                title={[n.text, ...(n.path ? [n.path, 'Click to show it in its folder'] : []), new Date(n.at).toLocaleString()].join('\n')}
                onclick={() => open(n)}
              >
                {#if n.kind === Kind.KindActivity || n.kind === Kind.KindExport}<span class="activity"></span>{:else}<StatusDot {tone} />{/if}
                <span class="text" class:failed-text={tone === 'failed'} class:unhealthy-text={tone === 'busy'}
                  >{n.text}{#if n.path}<span class="mono path"><span class="ltr">{abbreviateHome(n.path)}</span></span>{/if}</span
                >
                <span class="age">{gone ? 'Removed' : compactAgo((notices.now - n.at) / 1000)}</span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      <div class="foot">
        <label class:off={!notices.desktopSupported}>
          <input
            type="checkbox"
            role="switch"
            class="switch"
            checked={notices.desktop && notices.desktopSupported}
            disabled={!notices.desktopSupported}
            aria-describedby={notices.desktopSupported ? undefined : 'notifications-note'}
            onchange={(e) => void notices.setDesktop(e.currentTarget.checked)}
          />Desktop notifications
        </label>
        {#if !notices.desktopSupported}<span id="notifications-note" class="muted">Linux only</span>{/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .bell {
    position: relative;
    display: inline-flex;
    margin-left: auto;
  }

  .ib {
    position: relative;
  }

  .ib.open {
    background: var(--bg-hover);
    color: var(--text-strong);
  }

  .count {
    position: absolute;
    top: -2px;
    right: -4px;
    min-width: 16px;
    height: 16px;
    padding: 0 4px;
    box-sizing: border-box;
    border-radius: 8px;
    background: var(--error-text);
    color: var(--bg);
    font: 700 10px/16px var(--font-sans);
    text-align: center;
  }

  .news,
  .activity {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--accent);
  }

  .news {
    position: absolute;
    top: 4px;
    right: 4px;
  }

  .activity {
    flex: none;
  }

  .pop {
    position: absolute;
    right: 0;
    top: calc(100% + 6px);
    z-index: 30;
    display: flex;
    flex-direction: column;
    width: 420px;
    /* The header above it and the status bar below. */
    max-height: min(520px, calc(100vh - 100px));
    box-sizing: border-box;
    border: 1px solid var(--border-control);
    border-radius: var(--radius-control);
    background: var(--bg-button);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
    color: var(--text);
    font-size: 12px;
    outline: none;
  }

  .head,
  .foot {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 12px;
  }

  .head {
    border-bottom: 1px solid var(--border-control);
  }

  .foot {
    border-top: 1px solid var(--border-control);
  }

  h2 {
    margin: 0;
    font-size: 13px;
    font-weight: 600;
    color: var(--text-strong);
  }

  .none {
    margin: 0;
    padding: 24px 12px;
    text-align: center;
    color: var(--text-muted);
  }

  ul {
    flex: 1;
    min-height: 0;
    margin: 0;
    padding: 4px;
    overflow: auto;
    list-style: none;
  }

  .entry {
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
  }

  .entry:hover:not([aria-disabled='true']) {
    background: var(--bg-hover);
  }

  .entry:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }

  .entry[aria-disabled='true'] {
    cursor: default;
  }

  .text {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Cut at the start, so the file name stays in view. */
  .path {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    direction: rtl;
    text-align: left;
    font-size: 11px;
    color: var(--text-muted);
  }

  .ltr {
    direction: ltr;
    unicode-bidi: isolate;
  }

  .age {
    flex: none;
    color: var(--text-muted);
  }

  label {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
  }

  label.off {
    color: var(--text-muted);
    cursor: default;
  }
</style>
