<script lang="ts">
  import { untrack } from 'svelte';
  import type { SavedSearch } from '$lib/api/types';
  import { errorMessage } from '$lib/utils/format';
  import { matchesShortcut } from '$lib/utils/keyboard';
  import ActionDialog from './ActionDialog.svelte';

  let { saved, currentQuery, others, onSave, onClose } = $props<{
    /** The one to edit; without it a new one is made. */
    saved?: SavedSearch;
    currentQuery: string;
    others: SavedSearch[];
    onSave: (name: string, query: string) => Promise<unknown>;
    onClose: () => void;
  }>();

  let name = $state(untrack(() => saved?.name ?? currentQuery));
  let query = $state(untrack(() => saved?.query ?? currentQuery));
  let busy = $state(false);
  let error = $state('');

  async function save() {
    if (busy) return;
    const nextName = name.trim();
    const nextQuery = query.trim();
    if (!nextName) error = 'Enter a name.';
    else if (!nextQuery) error = 'Enter a search.';
    else if (others.some((other: SavedSearch) => other.name.toLowerCase() === nextName.toLowerCase())) error = `There is already a saved search named “${nextName}”.`;
    else if (saved && nextName === saved.name && nextQuery === saved.query) onClose();
    else {
      busy = true;
      error = '';
      try {
        await onSave(nextName, nextQuery);
        onClose();
      } catch (cause) {
        error = errorMessage(cause);
        busy = false;
      }
    }
  }

  function saveOnEnter(event: KeyboardEvent) {
    if (!matchesShortcut(event, 'Enter') || event.isComposing) return;
    event.preventDefault();
    void save();
  }
</script>

<ActionDialog title={saved ? 'Edit saved search' : 'Save search'} confirmText="Save" {busy} {error} onCancel={onClose} onConfirm={() => void save()}>
  {#snippet fields()}
    <label>
      <span>Name</span>
      <input bind:value={name} disabled={busy} autocomplete="off" onfocus={(event) => event.currentTarget.select()} oninput={() => (error = '')} onkeydown={saveOnEnter} />
    </label>
    <div class="saved-query">
      <label>
        <span>Search</span>
        <textarea rows="3" bind:value={query} disabled={busy} spellcheck="false" oninput={() => (error = '')} onkeydown={saveOnEnter}></textarea>
      </label>
      {#if currentQuery && currentQuery !== query.trim()}
        <button class="g-btn g-btn-sm" type="button" title={currentQuery} disabled={busy} onclick={() => { query = currentQuery; error = ''; }}>Use current search</button>
      {/if}
    </div>
  {/snippet}
</ActionDialog>

<style>
  .saved-query {
    display: grid;
    justify-items: start;
    gap: 8px;
  }

  .saved-query label {
    width: 100%;
  }

  .saved-query textarea {
    font-family: var(--font-mono);
    font-size: 12px;
    resize: vertical;
  }
</style>
