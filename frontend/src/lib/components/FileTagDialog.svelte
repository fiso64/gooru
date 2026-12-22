<script lang="ts">
  import { matchesShortcut, matchesShortcutModifiers } from '$lib/utils/keyboard';
  import { onMount, untrack } from 'svelte';
  import Icon from './Icon.svelte';
  import TagEditor from './TagEditor.svelte';
  import { groupTags } from '$lib/utils/format';
  import type { FileItem } from '$lib/api/types';
  import type { TagCandidate } from '$lib/utils/tagSuggestions';

  let {
    file,
    tagCandidates,
    initialMode = 'add',
    draft,
    busy = false,
    error = '',
    onInput,
    onMutate,
    onRemoveTag,
    onClose
  } = $props<{
    file: FileItem;
    tagCandidates: TagCandidate[];
    initialMode?: 'add' | 'remove';
    draft: string;
    busy?: boolean;
    error?: string;
    onInput: (value: string) => void;
    onMutate: (operation: 'add' | 'remove', tags: string) => void;
    onRemoveTag: (tag: string) => void;
    onClose: () => void;
  }>();

  let dialogRef = $state<HTMLDivElement | undefined>();
  let mode = $state<'add' | 'remove'>(untrack(() => initialMode));
  const tagGroups = $derived(groupTags(file.tags));
  const hasTagNamespaces = $derived(tagGroups.some((group) => Boolean(group.namespace)));

  function toggleMode() {
    onInput('');
    mode = mode === 'add' ? 'remove' : 'add';
  }

  onMount(() => {
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    queueMicrotask(() => dialogRef?.querySelector<HTMLInputElement>('input:not([disabled])')?.focus());

    function handleKeydown(event: KeyboardEvent) {
      if (!dialogRef) return;
      if (matchesShortcut(event, 'Escape')) {
        event.preventDefault();
        event.stopImmediatePropagation();
        if (!busy) onClose();
        return;
      }
      if (event.key !== 'Tab' || !(matchesShortcutModifiers(event) || matchesShortcutModifiers(event, { shift: true }))) return;

      const focusable = Array.from(
        dialogRef.querySelectorAll<HTMLElement>('input:not([disabled]), button:not([disabled]), [href], [tabindex]:not([tabindex="-1"])')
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

<div class="modal-backdrop" role="presentation">
  <div bind:this={dialogRef} class="action-dialog file-tag-dialog" role="dialog" aria-modal="true" aria-labelledby="file-tag-dialog-title" tabindex="-1">
    <div class="file-tag-heading">
      <div>
        <div class="g-eyebrow g-eyebrow-accent">Tags</div>
        <h2 id="file-tag-dialog-title">Edit tags · {file.name}</h2>
      </div>
      <button class="g-btn g-btn-ghost g-btn-sm g-btn-icon" type="button" aria-label="Close tag editor" disabled={busy} onclick={onClose}>
        <Icon name="close" size={14} />
      </button>
    </div>

    <div class="file-tag-list" aria-label={"Tags for " + file.name}>
      {#if !file.tags.length}
        <span class="file-tag-empty">No tags</span>
      {:else}
        {#each tagGroups as group (group.namespace)}
          <div class="file-tag-group">
            {#if group.namespace || hasTagNamespaces}
              <div class="lightbox-tag-group-head"><span>{group.namespace || 'OTHER'}</span><span>{group.tags.length}</span></div>
            {/if}
            <div class="lightbox-tag-list">
              {#each group.tags as tag}
                <span class="g-tag">
                  {#if tag.includes(':')}
                    <span class="ns">{tag.split(':')[0]}:</span><span>{tag.slice(tag.indexOf(':') + 1)}</span>
                  {:else}
                    <span>{tag}</span>
                  {/if}
                  <button class="g-tag-x" type="button" aria-label={"Remove " + tag} disabled={busy} onclick={() => onRemoveTag(tag)}>
                    <Icon name="close" size={11} />
                  </button>
                </span>
              {/each}
            </div>
          </div>
        {/each}
      {/if}
    </div>

    <TagEditor
      fileID={file.id}
      fileName={file.name}
      {draft}
      {busy}
      {error}
      tags={tagCandidates}
      existingTags={file.tags}
      {mode}
      {onInput}
      onCommit={(value) => onMutate(mode, value)}
      onModeToggle={toggleMode}
    />
  </div>
</div>

<style>
  .file-tag-dialog {
    width: min(620px, calc(100vw - 40px));
  }

  .file-tag-heading {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 18px;
    min-width: 0;
  }

  .file-tag-heading > div {
    /* Long unbroken filenames must shrink and wrap beside the close button. */
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .file-tag-heading > button {
    flex-shrink: 0;
  }

  .file-tag-heading h2 {
    margin-top: 5px;
  }

  .file-tag-list {
    min-width: 0;
    max-height: min(320px, 42vh);
    overflow: auto;
    display: grid;
    gap: 10px;
    padding: 10px 0 2px;
  }

  .file-tag-group {
    display: grid;
    min-width: 0;
    gap: 6px;
  }

  .file-tag-empty {
    color: var(--text-3);
    font-size: 12px;
  }
</style>
