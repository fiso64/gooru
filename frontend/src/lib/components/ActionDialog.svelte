<script lang="ts">
  import { matchesShortcut, matchesShortcutModifiers } from '$lib/utils/keyboard';
  import { flushSync, onMount, type Snippet } from 'svelte';
  import TagListInput from './TagListInput.svelte';
  import { parseTags } from '$lib/utils/format';
  import { placeModalInFullscreenViewer } from '$lib/utils/modal';
  import type { TagCandidate } from '$lib/utils/tagSuggestions';

  let {
    title,
    description = '',
    label,
    value,
    confirmText = 'Apply',
    destructive = false,
    busy = false,
    error = '',
    input = true,
    tagInput = false,
    multiline = false,
    placeholder,
    tagCandidates = [],
    fields,
    onInput,
    onCancel,
    onConfirm
  } = $props<{
    title: string;
    description?: string;
    label?: string;
    value?: string;
    confirmText?: string;
    destructive?: boolean;
    busy?: boolean;
    error?: string;
    input?: boolean;
    tagInput?: boolean;
    multiline?: boolean;
    placeholder?: string;
    tagCandidates?: TagCandidate[];
    /** Takes the place of the single input. */
    fields?: Snippet;
    onInput?: (value: string) => void;
    onCancel: () => void;
    onConfirm: () => void;
  }>();

  let dialogRef: HTMLDivElement | undefined;
  let tagDraft = $state('');
  let committedTags = $state<string[]>([]);

  function syncTagValue(tags: string[]) {
    committedTags = Array.from(new Set(tags));
    onInput?.(committedTags.join(' '));
  }

  function commitTagInput(raw: string) {
    syncTagValue([...committedTags, ...parseTags(raw)]);
    tagDraft = '';
  }

  function isEditableTarget(target: EventTarget | null) {
    if (!(target instanceof Element)) return false;
    return Boolean(target.closest('input, textarea, [contenteditable=""], [contenteditable="true"]'));
  }

  function hasOpenTagCompletions(target: EventTarget | null) {
    // On the input itself, or on the search bar around it.
    return target instanceof HTMLInputElement
      && target.closest('[aria-haspopup="listbox"]')?.getAttribute('aria-expanded') === 'true';
  }

  onMount(() => {
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (tagInput) committedTags = parseTags(value ?? '');

    queueMicrotask(() => {
      if (!input) {
        dialogRef?.focus();
        return;
      }
      const first = dialogRef?.querySelector<HTMLElement>('input:not([disabled]), textarea:not([disabled]), [contenteditable="true"]');
      (first ?? dialogRef)?.focus();
    });

    function handleKeydown(event: KeyboardEvent) {
      if (!dialogRef) return;
      if (matchesShortcut(event, 'Escape')) {
        if (hasOpenTagCompletions(event.target)) return;
        event.preventDefault();
        event.stopImmediatePropagation();
        if (!busy) onCancel();
        return;
      }
      if (matchesShortcut(event, 'Enter') || matchesShortcut(event, 'Enter', { ctrl: true }) || matchesShortcut(event, 'Enter', { meta: true })) {
        const modifiedSubmit = matchesShortcut(event, 'Enter', { ctrl: true }) || matchesShortcut(event, 'Enter', { meta: true });
        if (!modifiedSubmit && isEditableTarget(event.target)) return;
        event.preventDefault();
        event.stopImmediatePropagation();
        if (!busy) {
          if (modifiedSubmit && tagInput && tagDraft.trim()) {
            commitTagInput(tagDraft);
            flushSync();
          }
          onConfirm();
        }
        return;
      }
      if (event.key !== 'Tab' || !(matchesShortcutModifiers(event) || matchesShortcutModifiers(event, { shift: true }))) return;

      const focusable = Array.from(
        dialogRef.querySelectorAll<HTMLElement>('input:not([disabled]), textarea:not([disabled]), button:not([disabled]), [href], [tabindex]:not([tabindex="-1"])')
      ).filter((element) => !element.hasAttribute('hidden'));
      if (!focusable.length) {
        event.preventDefault();
        dialogRef.focus();
        return;
      }

      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const current = document.activeElement;
      if (event.shiftKey && (current === first || !dialogRef.contains(current))) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && (current === last || !dialogRef.contains(current))) {
        event.preventDefault();
        first.focus();
      }
    }

    window.addEventListener('keydown', handleKeydown, true);
    return () => {
      window.removeEventListener('keydown', handleKeydown, true);
      if (previousFocus?.isConnected) previousFocus.focus();
    };
  });
</script>

<div use:placeModalInFullscreenViewer class="modal-backdrop" role="presentation">
  <div bind:this={dialogRef} class="action-dialog" role="dialog" aria-modal="true" aria-labelledby="action-dialog-title" tabindex="-1">
    <h2 id="action-dialog-title">{title}</h2>
    {#if description}<p>{description}</p>{/if}
    {#if fields}
      {@render fields()}
    {:else if input}
      <label>
        <span>{label}</span>
        {#if tagInput}
          <div class="dialog-tags">
            <TagListInput label={label ?? 'Tags'} tags={committedTags} bind:draft={tagDraft} candidates={tagCandidates} {busy} onChange={syncTagValue} />
          </div>
        {:else if multiline}
          <textarea
            rows="4"
            value={value ?? ''}
            {placeholder}
            disabled={busy}
            spellcheck="false"
            oninput={(event) => onInput?.(event.currentTarget.value)}
          ></textarea>
        {:else}
          <input
            value={value ?? ''}
            disabled={busy}
            oninput={(event) => onInput?.(event.currentTarget.value)}
            onkeydown={(event) => { if (matchesShortcut(event, 'Enter') && !event.isComposing) { event.preventDefault(); onConfirm(); } }}
          />
        {/if}
      </label>
    {/if}
    {#if error}<div class="dialog-error">{error}</div>{/if}
    <div class="dialog-actions">
      <button class="g-btn g-btn-sm" type="button" disabled={busy} onclick={onCancel}>Cancel</button>
      <button class:danger={destructive} class="g-btn g-btn-sm" type="button" disabled={busy} onclick={onConfirm}>{busy ? 'Working' : confirmText}</button>
    </div>
  </div>
</div>

<style>
  .dialog-tags :global(.tag-autocomplete-list) {
    top: auto;
    bottom: calc(100% + 6px);
  }
</style>
