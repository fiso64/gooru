<script lang="ts">
  import type { Snippet } from 'svelte';

  let { label, role, open = $bindable(false), side = 'below', width = 190, padding = '5px', onOpen, onkeydown, children } = $props<{
    label: string;
    role: 'menu' | 'dialog';
    open?: boolean;
    /** Where the popover goes, seen from the button that opens it. */
    side?: 'below' | 'left';
    width?: number;
    padding?: string;
    onOpen?: () => void;
    onkeydown?: (event: KeyboardEvent) => void;
    children: Snippet;
  }>();
  let element: HTMLDivElement;
  let anchor: HTMLElement | undefined;
  // Pressing the button already closes the popover, as any press outside does.
  // The click that follows must not open it again.
  let closedByPress = false;

  /** For the click of the button that opens the popover. */
  export function toggle(button: HTMLElement) {
    const close = button === anchor && (closedByPress || element.matches(':popover-open'));
    closedByPress = false;
    if (close) return hide();
    anchor = button;
    element.showPopover();
    place();
    onOpen?.();
  }

  export function hide() {
    element.hidePopover();
  }

  function place() {
    if (!anchor) return;
    const margin = 8;
    const box = anchor.getBoundingClientRect();
    const { offsetWidth, offsetHeight } = element;
    const lowest = window.innerHeight - offsetHeight - margin;
    const left = (side === 'left' ? box.left - 6 : box.right) - offsetWidth;
    let top = side === 'left' ? box.top : box.bottom + 4;
    if (top > lowest) {
      const above = box.top - offsetHeight - 4;
      top = side === 'left' || above < margin ? lowest : above;
    }
    element.style.left = `${Math.max(margin, Math.min(left, window.innerWidth - offsetWidth - margin))}px`;
    element.style.top = `${Math.max(margin, top)}px`;
  }

  function handleKeydown(event: KeyboardEvent) {
    // Keys pressed here must not reach the shortcuts of the page behind.
    event.stopPropagation();
    onkeydown?.(event);
  }
</script>

<svelte:window
  onresize={() => { if (open) place(); }}
  onpointerdowncapture={(event) => (closedByPress = element.matches(':popover-open') && Boolean(anchor?.contains(event.target as Node)))}
  onkeydowncapture={() => (closedByPress = false)}
/>

<!-- The page's shortcuts stay off while any dialog is present, so the role only applies while open. -->
<div bind:this={element} class="popover" popover="auto" role={open ? role : undefined} aria-label={label} tabindex="-1" style:width={`${width}px`} style:padding onkeydown={handleKeydown} ontoggle={(event) => (open = event.newState === 'open')}>
  {@render children()}
</div>

<style>
  .popover {
    position: fixed;
    inset: auto;
    max-width: calc(100vw - 16px);
    max-height: calc(100vh - 16px);
    margin: 0;
    overflow-y: auto;
    border: 1px solid var(--border-strong);
    border-radius: var(--r-3);
    background: var(--surface);
    color: var(--text);
    box-shadow: 0 10px 30px color-mix(in srgb, black 30%, transparent);
  }
</style>
