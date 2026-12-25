<script lang="ts">
  import { onMount } from 'svelte';
  import { useQueryClient } from '@tanstack/svelte-query';
  import { ApiClient, ApiError } from '$lib/api/client';
  import type { Setting, TagItem } from '$lib/api/types';
  import { createAllTagsQuery } from '$lib/queries/library';
  import { authState } from '$lib/stores/auth';
  import { isGridDirection, nextGridIndex } from '$lib/utils/gridNavigation';
  import { errorMessage, tagWithoutNamespace } from '$lib/utils/format';
  import ActionDialog from './ActionDialog.svelte';
  import Icon from './Icon.svelte';
  import PopupMenu from './PopupMenu.svelte';
  import { matchesShortcut, matchesShortcutModifiers, isEditableShortcutTarget } from '$lib/utils/keyboard';

  let {
    libraryCount,
    onTag,
    onNamespace
  } = $props<{
    libraryCount: number;
    onTag: (tag: string) => void;
    onNamespace: (namespace: string) => void;
  }>();

  let showUnlisted = $state(false);
  const allTagsQuery = createAllTagsQuery(
    () => Boolean($authState.user),
    () => $authState.user?.username ?? '',
    () => showUnlisted
  );
  const tags = $derived(allTagsQuery.data?.tags ?? []);
  const unlisted = $derived(allTagsQuery.data?.unlisted ?? []);
  const unlistedCount = $derived(unlisted.reduce((total, item) => total + item.tags, 0));
  const loading = $derived(allTagsQuery.isLoading);
  const error = $derived(allTagsQuery.isError ? errorMessage(allTagsQuery.error) : '');
  const completeLibraryCount = $derived(allTagsQuery.data?.library_count ?? libraryCount);

  const queryClient = useQueryClient();
  let hiddenSetting = $state.raw<Setting>();
  const hiddenTags = $derived(new Set((hiddenSetting?.value ?? []) as string[]));
  let menu: PopupMenu;
  let menuTag = $state('');
  let menuOpen = $state(false);
  let hiding = $state(false);
  let hideError = $state('');
  let rename = $state<{ from: string; to: string; merging: boolean; busy: boolean; error: string } | null>(null);

  onMount(loadHiddenTags);

  async function loadHiddenTags() {
    try {
      const { settings } = await new ApiClient().getSettings();
      hiddenSetting = settings.find((setting) => setting.name === 'ui.hidden_tags');
    } catch {
      // The tags are still browsable; hiding is just not offered.
      hiddenSetting = undefined;
    }
  }

  function toggleMenu(event: MouseEvent, tag: string) {
    hideError = '';
    menuTag = tag;
    menu.toggle(event.currentTarget as HTMLElement);
  }

  async function refreshLibrary() {
    await Promise.all([queryClient.invalidateQueries({ queryKey: ['files'] }), queryClient.invalidateQueries({ queryKey: ['library'] })]);
  }

  async function toggleHidden() {
    if (hiding) return;
    hiding = true;
    const value = hiddenTags.has(menuTag) ? [...hiddenTags].filter((tag) => tag !== menuTag) : [...hiddenTags, menuTag];
    try {
      const { settings } = await new ApiClient($authState.csrfToken).updateSettings([{ name: 'ui.hidden_tags', value }]);
      hiddenSetting = settings.find((setting) => setting.name === 'ui.hidden_tags');
      menu.hide();
      void refreshLibrary();
    } catch (cause) {
      hideError = errorMessage(cause);
    } finally {
      hiding = false;
    }
  }

  function startRename() {
    menu.hide();
    rename = { from: menuTag, to: menuTag, merging: false, busy: false, error: '' };
  }

  async function submitRename() {
    if (!rename || rename.busy) return;
    const to = rename.to.trim();
    if (!to || to === rename.from) {
      rename.error = 'Enter a new name.';
      return;
    }
    rename.busy = true;
    rename.error = '';
    try {
      await new ApiClient($authState.csrfToken).renameTag(rename.from, to, rename.merging);
      rename = null;
      await Promise.all([refreshLibrary(), loadHiddenTags()]);
    } catch (cause) {
      if (!rename) return;
      const taken = !rename.merging && cause instanceof ApiError && cause.code === 'tag_exists';
      Object.assign(rename, taken ? { to, merging: true, busy: false } : { busy: false, error: errorMessage(cause) });
    }
  }

  function mergeDescription(from: string, to: string) {
    const text = `“${to}” already exists, so the tags will be merged: every file with “${from}” gets “${to}” instead. This cannot be undone.`;
    if (hiddenTags.has(from) === hiddenTags.has(to)) return text;
    return `${text} ${hiddenTags.has(to) ? `“${to}” is hidden, so these files will be hidden too.` : `“${from}” is hidden, so all files with “${to}” will be hidden.`}`;
  }

  // A library can have 100,000 tags or more. Tiles are added as the page is scrolled.
  const tileStep = 600;
  const byName = new Intl.Collator();
  let filter = $state('');
  let tileLimit = $state(tileStep);
  let tagPage = $state<HTMLElement | undefined>();
  const preferredNamespaces = ['', 'rating', 'subject', 'location', 'people', 'color', 'year', 'collection', 'film', 'camera'];

  const grouped = $derived.by(() => {
    const needle = filter.trim().toLowerCase();
    const groups = new Map<string, TagItem[]>();
    for (const tag of tags) {
      if (needle && !tag.name.toLowerCase().includes(needle)) continue;
      const key = tag.namespace ?? '';
      const items = groups.get(key) ?? [];
      items.push(tag);
      groups.set(key, items);
    }

    // Unlisted tags come first once they are asked for.
    const first = [...unlisted.map((item) => item.namespace), ...preferredNamespaces];
    const ordered = [
      ...first.filter((namespace) => groups.has(namespace)),
      ...Array.from(groups.keys())
        .filter((namespace) => !first.includes(namespace))
        .sort((a, b) => a.localeCompare(b))
    ];

    return ordered.map((namespace) => ({
      namespace,
      label: namespace || 'tags',
      tags: (groups.get(namespace) ?? []).sort((a, b) => (b.count ?? 0) - (a.count ?? 0) || byName.compare(a.name, b.name))
    }));
  });

  const shownGroups = $derived.by(() => {
    let left = tileLimit;
    const shown: Array<(typeof grouped)[number] & { total: number }> = [];
    for (const group of grouped) {
      if (left <= 0) break;
      shown.push({ ...group, tags: group.tags.slice(0, left), total: group.tags.length });
      left -= group.tags.length;
    }
    return shown;
  });
  const moreTiles = $derived(grouped.reduce((total, group) => total + group.tags.length, 0) > tileLimit);

  function addTilesNearEnd(node: HTMLElement) {
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((entry) => entry.isIntersecting)) tileLimit += tileStep;
    }, { rootMargin: '1200px 0px' });
    observer.observe(node);
    return () => observer.disconnect();
  }

  function focusFirstTag(event: KeyboardEvent) {
    if (event.defaultPrevented || !matchesShortcut(event, 'ArrowDown') || isEditableShortcutTarget(event.target)) return;
    if (document.activeElement instanceof HTMLElement && document.activeElement.classList.contains('tagscloud-item')) return;
    const first = tagPage?.querySelector<HTMLButtonElement>('.tagscloud-item:not(.skeleton)');
    if (!first) return;
    event.preventDefault();
    first.focus({ preventScroll: true });
    first.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }

  function handleGridKeydown(event: KeyboardEvent) {
    if (!matchesShortcutModifiers(event) || !isGridDirection(event.key) || !(event.target instanceof HTMLButtonElement) || !event.target.classList.contains('tagscloud-item')) return;
    const buttons = Array.from(tagPage?.querySelectorAll<HTMLButtonElement>('.tagscloud-item:not(.skeleton)') ?? []);
    const currentIndex = buttons.indexOf(event.target);
    if (currentIndex < 0) return;
    const nextIndex = nextGridIndex(buttons.map((button) => button.getBoundingClientRect()), currentIndex, event.key);
    if (nextIndex === currentIndex) return;
    event.preventDefault();
    buttons[nextIndex]?.focus({ preventScroll: true });
    buttons[nextIndex]?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }

  function handleTagPageKeydown(event: KeyboardEvent) {
    handleGridKeydown(event);
    focusFirstTag(event);
  }
</script>

<svelte:window onkeydown={handleTagPageKeydown} />

<main class="main">
  <div bind:this={tagPage} class="page">
    <div class="page-header">
      <div class="g-eyebrow g-eyebrow-accent">Tags</div>
      <h1>{tags.length.toLocaleString()} tags across {completeLibraryCount.toLocaleString()} files</h1>
      {#if unlistedCount}
        <p class="tags-unlisted">
          {#if showUnlisted}Including{:else}Not listed:{/if} {unlistedCount.toLocaleString()} {unlistedCount === 1 ? 'tag' : 'tags'} in {unlisted.map((item) => item.namespace).join(', ')}
          <button type="button" class="g-btn g-btn-sm" aria-pressed={showUnlisted} disabled={allTagsQuery.isPlaceholderData} onclick={() => { showUnlisted = !showUnlisted; tileLimit = tileStep; }}>{showUnlisted ? 'Hide' : 'Show'}</button>
        </p>
      {/if}
    </div>

    <div class="tag-filter-sticky">
      <label class="sr-only" for="tag-filter">Filter tags</label>
      <input id="tag-filter" class="g-input" placeholder="Filter tags…" bind:value={filter} oninput={() => (tileLimit = tileStep)} />
    </div>

    {#if loading}
      <div class="tagscloud">
        {#each Array.from({ length: 10 }) as _}
          <div class="tagscloud-item skeleton"><span>Loading</span><span class="count">--</span></div>
        {/each}
      </div>
    {:else if error}
      <div class="empty-row error-state">{error}</div>
    {:else if grouped.length}
      {#each shownGroups as group (group.namespace)}
        <section>
          <div class="tag-ns-header">
            <h3 class:tag-group-ns={group.namespace}>{group.label}</h3>
            <span class="count">{group.total.toLocaleString()} {group.total === 1 ? 'tag' : 'tags'}</span>
          </div>
          <div class="tagscloud">
            {#each group.tags as tag (tag.name)}
              {@const hidden = hiddenTags.has(tag.name)}
              <div class="tag-tile" class:is-hidden={hidden} class:is-open={menuOpen && menuTag === tag.name}>
              <button class="tagscloud-item" type="button" title={tag.name} onclick={() => onTag(tag.name)}>
                {#if hidden}<Icon name="eye_off" size={13} /><span class="sr-only">Hidden</span>{/if}
                <span class="tag-name">{tagWithoutNamespace(tag.name, group.namespace)}</span>
                <span class="count">{(tag.count ?? 0).toLocaleString()}</span>
              </button>
              <button class="tag-more" type="button" title="Rename or hide" aria-label={`Options for ${tag.name}`} aria-haspopup="menu" aria-expanded={menuOpen && menuTag === tag.name} onclick={(event) => toggleMenu(event, tag.name)}><Icon name="more" size={14} /></button>
              </div>
            {/each}
          </div>
        </section>
      {/each}
      {#if moreTiles}{#key tileLimit}<div {@attach addTilesNearEnd}></div>{/key}{/if}
    {:else if tags.length}
      <div class="empty-row">No tags match “{filter}”.</div>
    {:else}
      <div class="empty-row">No tags have been indexed yet.</div>
    {/if}
  </div>
</main>

<PopupMenu bind:this={menu} bind:open={menuOpen} label={`Options for ${menuTag}`}>
  <button type="button" role="menuitem" onclick={startRename}>Rename…</button>
  {#if hiddenSetting}
    <button type="button" role="menuitem" disabled={hiding || Boolean(hiddenSetting.locked)} onclick={toggleHidden}>{hiddenTags.has(menuTag) ? 'Show in library' : 'Hide from library'}</button>
    {#if hiddenSetting.locked}<p>Hidden tags are set in the config file.</p>{/if}
  {/if}
  {#if hideError}<p class="setting-error" role="alert">{hideError}</p>{/if}
</PopupMenu>

{#if rename?.merging}
  <ActionDialog
    title="Merge tags?"
    description={mergeDescription(rename.from, rename.to)}
    confirmText="Merge"
    destructive
    input={false}
    busy={rename.busy}
    error={rename.error}
    onCancel={() => { if (rename) Object.assign(rename, { merging: false, error: '' }); }}
    onConfirm={() => void submitRename()}
  />
{:else if rename}
  <ActionDialog
    title="Rename tag"
    description={`Renames ${rename.from} on every file. Saved searches keep the old name.`}
    label="New name"
    value={rename.to}
    confirmText="Rename"
    busy={rename.busy}
    error={rename.error}
    onInput={(value) => { if (rename) rename.to = value; }}
    onCancel={() => (rename = null)}
    onConfirm={() => void submitRename()}
  />
{/if}

<style>
  .tags-unlisted {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 10px;
  }

  .tag-tile {
    position: relative;
    min-width: 0;
  }

  .tag-tile .tagscloud-item {
    width: 100%;
  }

  .tag-tile .tag-name {
    flex: 1;
    text-align: left;
  }

  .tag-tile :global(.tagscloud-item > svg) {
    flex: none;
  }

  .tag-tile.is-hidden .tagscloud-item {
    color: var(--text-3);
  }

  /* The button takes the count's place while the tile is in use. */
  .tag-more {
    position: absolute;
    inset: 1px 1px 1px auto;
    display: grid;
    place-items: center;
    width: 34px;
    border: 0;
    border-radius: var(--r-3);
    background: var(--surface-2);
    color: var(--text-2);
    opacity: 0;
    cursor: pointer;
  }

  .tag-more:hover {
    color: var(--text);
  }

  .tag-tile:hover .tag-more,
  .tag-tile.is-open .tag-more,
  .tag-more:focus-visible {
    opacity: 1;
  }

  /* Without a pointer to hover with, the button gets its own space. */
  @media (hover: none) {
    .tag-tile .tagscloud-item {
      padding-right: 40px;
    }

    .tag-more {
      background: none;
      opacity: 1;
    }
  }

  :global(.tagscloud-item:focus-visible) {
    outline: 2px dashed currentColor;
    outline-offset: 3px;
    box-shadow: 0 0 0 2px var(--panel), 0 0 0 4px currentColor;
  }
</style>
