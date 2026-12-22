<script lang="ts">
  import type { Snippet } from 'svelte';

  let { label, open = $bindable(false), side = 'below', children } = $props<{
    label: string;
    open?: boolean;
    /** Where the menu goes, seen from the element that opened it. */
    side?: 'below' | 'left';
    children: Snippet;
  }>();
  let menu: HTMLDivElement;

  export function show(anchor: HTMLElement) {
    menu.showPopover();
    const box = anchor.getBoundingClientRect();
    const left = (side === 'left' ? box.left - 6 : box.right) - menu.offsetWidth;
    let top = side === 'left' ? box.top : box.bottom + 4;
    if (top + menu.offsetHeight + 8 > window.innerHeight) {
      top = side === 'left' ? window.innerHeight - menu.offsetHeight - 8 : box.top - menu.offsetHeight - 4;
    }
    menu.style.left = `${Math.max(8, left)}px`;
    menu.style.top = `${Math.max(8, top)}px`;
    items()[0]?.focus();
  }

  export function hide() {
    menu.hidePopover();
  }

  function items() {
    return Array.from(menu.querySelectorAll<HTMLElement>('[role="menuitem"]:not(:disabled)'));
  }

  function handleKeydown(event: KeyboardEvent) {
    // Keys pressed here must not reach the shortcuts of the page behind.
    event.stopPropagation();
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    event.preventDefault();
    const all = items();
    const current = all.indexOf(document.activeElement as HTMLElement);
    all.at((current + (event.key === 'ArrowDown' ? 1 : -1)) % all.length)?.focus();
  }
</script>

<div bind:this={menu} class="popup-menu" popover="auto" role="menu" aria-label={label} tabindex="-1" onkeydown={handleKeydown} ontoggle={(event) => (open = event.newState === 'open')}>
  {@render children()}
</div>

<style>
  .popup-menu {
    position: fixed;
    inset: auto;
    width: 190px;
    max-height: calc(100vh - 16px);
    margin: 0;
    padding: 5px;
    overflow-y: auto;
    border: 1px solid var(--border-strong);
    border-radius: var(--r-3);
    background: var(--surface);
    color: var(--text);
    box-shadow: 0 10px 30px color-mix(in srgb, black 30%, transparent);
  }

  .popup-menu :global([role='menuitem']) {
    display: block;
    width: 100%;
    padding: 7px 9px;
    border: 0;
    border-radius: var(--r-2);
    background: none;
    color: inherit;
    font-size: 13px;
    text-align: left;
    text-decoration: none;
    overflow-wrap: anywhere;
    cursor: pointer;
  }

  .popup-menu :global([role='menuitem']:hover:not(:disabled)),
  .popup-menu :global([role='menuitem']:focus-visible) {
    background: var(--surface-2);
  }

  .popup-menu :global([role='menuitem']:disabled) {
    color: var(--text-4);
    cursor: default;
  }

  .popup-menu :global(p) {
    margin: 2px 9px 6px;
    font-size: 12px;
  }

  /* A heading, after the items of another group. */
  .popup-menu :global([role='menuitem'] + p:not(:last-child)) {
    margin-top: 12px;
  }

  .popup-menu :global(p:not(.setting-error)) {
    color: var(--text-3);
  }
</style>
