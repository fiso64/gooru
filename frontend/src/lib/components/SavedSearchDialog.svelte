<script lang="ts" module>
  import type { SavedSearch } from '$lib/api/types';

  export type SavedSearchFields = Pick<SavedSearch, 'name' | 'query' | 'sort' | 'order'>;
</script>

<script lang="ts">
  import { untrack } from 'svelte';
  import { errorMessage } from '$lib/utils/format';
  import { fileSortOptions, sortOrderLabel } from '$lib/utils/fileSort';
  import { matchesShortcut } from '$lib/utils/keyboard';
  import ActionDialog from './ActionDialog.svelte';
  import Icon from './Icon.svelte';
  import { hasSmartTerm } from '$lib/search/tokens';
  import SearchBar from './SearchBar.svelte';
  import { createSuggestionsQuery } from '$lib/queries/library';
  import { runtimeConfig } from '$lib/stores/runtimeConfig';

  let { saved, current, others, authScope, onSave, onClose } = $props<{
    /** The one to edit; without it a new one is made. */
    saved?: SavedSearch;
    /** What the library shows. */
    current: Omit<SavedSearchFields, 'name'>;
    others: SavedSearch[];
    authScope: number;
    onSave: (fields: SavedSearchFields) => Promise<unknown>;
    onClose: () => void;
  }>();

  let name = $state(untrack(() => saved?.name ?? current.query));
  let query = $state(untrack(() => saved?.query ?? current.query));
  let sort = $state(untrack(() => saved?.sort ?? current.sort));
  let order = $state(untrack(() => saved?.order ?? current.order));
  let searchBar: SearchBar;
  let draft = $state('');
  const suggestions = createSuggestionsQuery(() => true, () => draft, () => query, () => authScope);
  const isCurrent = $derived(query.trim() === current.query && sort === current.sort && order === current.order);
  let busy = $state(false);
  let error = $state('');

  async function save() {
    if (busy) return;
    const nextName = name.trim();
    const nextQuery = searchBar.currentQuery();
    if (!nextName) error = 'Enter a name.';
    else if (!nextQuery) error = 'Enter a search.';
    else if (others.some((other: SavedSearch) => other.name.toLowerCase() === nextName.toLowerCase())) error = `There is already a saved search named “${nextName}”.`;
    else {
      busy = true;
      error = '';
      try {
        await onSave({ name: nextName, query: nextQuery, sort, order });
        onClose();
      } catch (cause) {
        error = errorMessage(cause);
        busy = false;
      }
    }
  }

  function useCurrent() {
    ({ query, sort, order } = current);
    error = '';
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
      <span>Search</span>
      <SearchBar
        bind:this={searchBar}
        embedded
        label="Search"
        value={query}
        suggestions={suggestions.data?.items ?? []}
        metaTags={suggestions.data?.meta_tags ?? []}
        tags={[]}
        presentation={$runtimeConfig.uiTheme === 'booru-style' ? 'text' : 'tokens'}
        showShortcutHint={false}
        onDraftInput={(value) => { draft = value.trim(); error = ''; }}
        onCommit={(value) => { query = value; error = ''; }}
        onSubmit={() => void save()}
      />
      {#if current.query && !isCurrent}
        <button class="g-btn g-btn-sm" type="button" title={current.query} disabled={busy} onclick={useCurrent}>Use current search</button>
      {/if}
    </div>
    {#if !hasSmartTerm(query)}<div class="saved-sort">
      <span id="saved-sort-label">Sort by</span>
      <div class="saved-sort-controls">
        <div class="seg" role="group" aria-labelledby="saved-sort-label">
          {#each fileSortOptions as option}
            <button class:active={sort === option.value} type="button" aria-pressed={sort === option.value} disabled={busy} onclick={() => (sort = option.value)}>{option.label}</button>
          {/each}
        </div>
        <button class="g-btn g-btn-sm" type="button" title="Sort direction" disabled={busy} onclick={() => (order = order === 'desc' ? 'asc' : 'desc')}>
          <Icon name="sort" size={14} /> {sortOrderLabel(sort, order)}
        </button>
      </div>
    </div>{/if}
  {/snippet}
</ActionDialog>

<style>
  .saved-query,
  .saved-sort {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 7px;
  }

  .saved-query > .g-btn {
    justify-self: start;
  }

  /* Looks like the name field above it. */
  .saved-query :global(.searchbar) {
    border-radius: var(--r-2);
  }

  .saved-query > span,
  .saved-sort > span {
    color: var(--text-3);
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .saved-sort-controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
</style>
