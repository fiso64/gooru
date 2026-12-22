<script lang="ts">
  import type { Snippet } from 'svelte';
  import Popover from './Popover.svelte';

  let { label, open = $bindable(false), side = 'below', width = 190, children } = $props<{
    label: string;
    open?: boolean;
    side?: 'below' | 'left';
    width?: number;
    /** Elements with the role `menuitem`; a paragraph is a heading or a note. */
    children: Snippet;
  }>();
  let popover: Popover;
  let list: HTMLDivElement;

  export function toggle(button: HTMLElement) {
    popover.toggle(button);
  }

  export function hide() {
    popover.hide();
  }

  function items() {
    return Array.from(list.querySelectorAll<HTMLElement>('[role="menuitem"]:not(:disabled)'));
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    event.preventDefault();
    const all = items();
    const current = all.indexOf(document.activeElement as HTMLElement);
    all.at((current + (event.key === 'ArrowDown' ? 1 : -1)) % all.length)?.focus();
  }
</script>

<Popover bind:this={popover} bind:open role="menu" {label} {side} {width} onOpen={() => items()[0]?.focus()} onkeydown={handleKeydown}>
  <div bind:this={list} class="popup-menu" role="presentation">
    {@render children()}
  </div>
</Popover>

<style>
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
